package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/app"
	"scalable-url-shortener/backend/internal/cache"
	"scalable-url-shortener/backend/internal/config"
	"scalable-url-shortener/backend/internal/database"
	"scalable-url-shortener/backend/internal/queue"
	"scalable-url-shortener/backend/migrations"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPoolWithConfig(ctx, cfg.DatabaseURL, database.PoolConfig{
		MaxConns:          cfg.DBMaxConns,
		MinConns:          cfg.DBMinConns,
		MaxConnLifetime:   cfg.DBMaxConnLifetime,
		MaxConnIdleTime:   cfg.DBMaxConnIdleTime,
		HealthCheckPeriod: cfg.DBHealthCheckPeriod,
	})
	if err != nil {
		logger.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool, migrations.Files); err != nil {
		logger.Error("failed to run migrations", "error", err)
		os.Exit(1)
	}

	var cacheStore cache.Store
	var pubSub *cache.RedisPubSub
	if cfg.RedisURL != "" {
		redisClient, err := cache.NewRedisClient(ctx, cfg.RedisURL)
		if err != nil {
			logger.Warn("redis unavailable, continuing without cache", "error", err)
		} else {
			defer func() { _ = redisClient.Close() }()
			cacheStore = cache.NewRedisStore(redisClient, logger)
			pubSub = cache.NewRedisPubSub(redisClient, logger)
			logger.Info("redis cache and pubsub connected", "ttl", cfg.RedisCacheTTL.String())
		}
	}

	workerPool := queue.NewPool("background", cfg.WorkerCount, cfg.WorkerQueueSize, 10*time.Second, logger)
	workerPool.Start()
	logger.Info("background worker pool started", "workers", cfg.WorkerCount, "capacity", cfg.WorkerQueueSize)

	analytics.StartRollupWorker(ctx, pool, 5*time.Minute, logger)

	container, err := app.NewContainer(ctx, cfg, pool, logger, app.RuntimeDeps{
		Cache:   cacheStore,
		PubSub:  pubSub,
		Workers: workerPool,
	})
	if err != nil {
		logger.Error("failed to wire application dependencies", "error", err)
		os.Exit(1)
	}

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      app.NewRouter(container),
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	go func() {
		logger.Info("server starting", "port", cfg.Port, "env", cfg.AppEnv)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down server")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("server shutdown failed", "error", err)
		os.Exit(1)
	}
	if err := workerPool.Shutdown(shutdownCtx); err != nil {
		logger.Warn("worker pool shutdown timed out", "error", err)
	}
	logger.Info("server stopped", "queue_stats", workerPool.Stats())
}
