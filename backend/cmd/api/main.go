package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"scalable-url-shortener/backend/internal/access"
	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/config"
	"scalable-url-shortener/backend/internal/database"
	"scalable-url-shortener/backend/internal/domain"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/profile"
	"scalable-url-shortener/backend/internal/shortener"
	"scalable-url-shortener/backend/migrations"
)

func main() {
	//membuat logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	//load config 
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	//membuat context
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	//membuka koneksi ke database
	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	//cek apakah migration berhasil
	if err := database.Migrate(ctx, pool, migrations.Files); err != nil {
		logger.Error("failed to run migrations", "error", err)
		os.Exit(1)
	}

	//merangkai DI
	tokenManager := auth.NewTokenManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTExpiresIn)
	userRepo := auth.NewPostgresRepository(pool)
	authService, err := auth.NewService(userRepo, tokenManager)
	if err != nil {
		logger.Error("failed to initialize auth service", "error", err)
		os.Exit(1)
	}
	if len(cfg.AdminEmails) > 0 {
		authService.SetBootstrapAdminEmails(cfg.AdminEmails)
	}
	cookieMaxAge := int(cfg.JWTExpiresIn.Seconds())
	authHandler := auth.NewHandler(
		authService,
		logger,
		cfg.CookieName,
		cfg.CookieSecure,
		cookieMaxAge,
	)

	profileRepo := profile.NewPostgresRepository(pool)
	profileService := profile.NewService(profileRepo, tokenManager)
	profileHandler := profile.NewHandler(
		profileService,
		logger,
		cfg.CookieName,
		cfg.CookieSecure,
		cookieMaxAge,
	)

	accessRepo := access.NewPostgresRepository(pool)
	if len(cfg.AdminEmails) > 0 {
		promoted, err := accessRepo.PromoteEmailsToAdmin(ctx, cfg.AdminEmails)
		if err != nil {
			logger.Error("failed to promote bootstrap admins", "error", err)
			os.Exit(1)
		}
		if promoted > 0 {
			logger.Info("promoted bootstrap administrators", "count", promoted)
		}
	}
	accessService := access.NewService(accessRepo)
	accessHandler := access.NewHandler(accessService, logger)

	shortenerRepo := shortener.NewPostgresRepository(pool)
	shortenerService := shortener.NewService(shortenerRepo, cfg.AppEnv != "production")
	selfHosts := []string{"localhost:" + cfg.Port, "127.0.0.1:" + cfg.Port}
	for _, origin := range cfg.CORSAllowedOrigins {
		if parsed, err := url.Parse(origin); err == nil && parsed.Host != "" {
			selfHosts = append(selfHosts, parsed.Host)
		}
	}
	shortenerService.SetSelfHosts(selfHosts...)
	domainRepo := domain.NewPostgresRepository(pool)
	domainService := domain.NewService(domainRepo)
	domainService.SetReservedHosts(selfHosts...)
	domainHandler := domain.NewHandler(domainService, logger)

	shortenerService.SetDomainResolver(domainService)
	shortenerService.SetPublicBaseURL(cfg.PublicBaseURL)

	analyticsRepo := analytics.NewPostgresRepository(pool)
	analyticsHub := analytics.NewHub()
	analyticsService := analytics.NewService(analyticsRepo, analyticsHub)
	analyticsService.SetLinkLookup(func(lookupCtx context.Context, linkID string) (analytics.LinkInfo, error) {
		item, err := shortenerRepo.FindByID(lookupCtx, linkID)
		if err != nil {
			if errors.Is(err, shortener.ErrNotFound) {
				return analytics.LinkInfo{}, analytics.ErrLinkNotFound
			}
			return analytics.LinkInfo{}, err
		}
		return analytics.LinkInfo{
			ID:          item.ID,
			UserID:      item.UserID,
			Code:        item.Code,
			OriginalURL: item.OriginalURL,
			Domain:      item.Domain,
		}, nil
	})
	shortenerService.SetClickRecorder(clickRecorderAdapter{svc: analyticsService, logger: logger})
	analyticsHandler := analytics.NewHandler(analyticsService, logger)

	shortenerHandler := shortener.NewHandler(shortenerService, logger)

	requireAuth := auth.RequireRole(tokenManager, cfg.CookieName, accessService.ResolveRole, auth.RoleUser, auth.RoleAdmin)
	optionalAuth := auth.OptionalAuth(tokenManager, cfg.CookieName, accessService.ResolveRole)
	requireAdmin := auth.RequireRole(tokenManager, cfg.CookieName, accessService.ResolveRole, auth.RoleAdmin)

	//membuka serve
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(pingCtx); err != nil {
			logger.Error("health check failed", "error", err)
			httpx.WriteError(w, http.StatusServiceUnavailable, "Database tidak tersedia.")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /api/auth/register", authHandler.Register)
	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.HandleFunc("POST /api/auth/logout", authHandler.Logout)
	mux.Handle(
		"GET /api/auth/me",
		requireAuth(http.HandlerFunc(authHandler.Me)),
	)

	mux.Handle(
		"GET /api/profile",
		requireAuth(http.HandlerFunc(profileHandler.GetProfile)),
	)
	mux.Handle(
		"PUT /api/profile",
		requireAuth(http.HandlerFunc(profileHandler.UpdateProfile)),
	)
	mux.Handle(
		"PUT /api/profile/password",
		requireAuth(http.HandlerFunc(profileHandler.ChangePassword)),
	)
	mux.Handle(
		"DELETE /api/profile",
		requireAuth(http.HandlerFunc(profileHandler.DeleteAccount)),
	)

	mux.Handle(
		"GET /api/access/me",
		optionalAuth(http.HandlerFunc(accessHandler.Overview)),
	)
	mux.Handle(
		"GET /api/admin/users",
		requireAdmin(http.HandlerFunc(accessHandler.ListUsers)),
	)
	mux.Handle(
		"PUT /api/admin/users/{id}/role",
		requireAdmin(http.HandlerFunc(accessHandler.UpdateUserRole)),
	)
	mux.Handle(
		"DELETE /api/admin/users/{id}",
		requireAdmin(http.HandlerFunc(accessHandler.DeleteUser)),
	)

	mux.Handle(
		"POST /api/urls",
		optionalAuth(http.HandlerFunc(shortenerHandler.Create)),
	)
	mux.Handle(
		"GET /api/urls/check",
		optionalAuth(http.HandlerFunc(shortenerHandler.CheckAlias)),
	)
	mux.Handle(
		"GET /api/urls/generate",
		optionalAuth(http.HandlerFunc(shortenerHandler.GenerateCode)),
	)
	mux.Handle(
		"GET /api/urls/quota",
		optionalAuth(http.HandlerFunc(shortenerHandler.Quota)),
	)
	mux.Handle(
		"GET /api/urls/resolve/{code}",
		optionalAuth(http.HandlerFunc(shortenerHandler.Resolve)),
	)
	mux.Handle(
		"GET /api/urls/status/{code}",
		optionalAuth(http.HandlerFunc(shortenerHandler.ValidateStatusByCode)),
	)
	mux.Handle(
		"GET /api/urls",
		requireAuth(http.HandlerFunc(shortenerHandler.List)),
	)
	mux.Handle(
		"GET /api/urls/{id}",
		requireAuth(http.HandlerFunc(shortenerHandler.GetByID)),
	)
	mux.Handle(
		"PUT /api/urls/{id}",
		requireAuth(http.HandlerFunc(shortenerHandler.Update)),
	)
	mux.Handle(
		"POST /api/urls/{id}/activate",
		requireAuth(http.HandlerFunc(shortenerHandler.Activate)),
	)
	mux.Handle(
		"POST /api/urls/{id}/deactivate",
		requireAuth(http.HandlerFunc(shortenerHandler.Deactivate)),
	)
	mux.Handle(
		"POST /api/urls/{id}/validate",
		requireAuth(http.HandlerFunc(shortenerHandler.ValidateStatusByID)),
	)
	mux.Handle(
		"PUT /api/urls/{id}/expiration",
		requireAuth(http.HandlerFunc(shortenerHandler.UpdateExpiration)),
	)
	mux.Handle(
		"PUT /api/urls/{id}/password",
		requireAuth(http.HandlerFunc(shortenerHandler.UpdatePassword)),
	)
	mux.Handle(
		"PUT /api/urls/{id}/redirect-code",
		requireAuth(http.HandlerFunc(shortenerHandler.UpdateRedirectCode)),
	)
	mux.Handle(
		"POST /api/urls/{code}/unlock",
		optionalAuth(http.HandlerFunc(shortenerHandler.Unlock)),
	)
	mux.Handle(
		"DELETE /api/urls/{id}",
		requireAuth(http.HandlerFunc(shortenerHandler.Delete)),
	)
	mux.HandleFunc("GET /s/{code}", shortenerHandler.Redirect)
	mux.HandleFunc("POST /s/{code}", shortenerHandler.UnlockFormSubmit)

	mux.Handle(
		"POST /api/urls/bulk",
		requireAuth(http.HandlerFunc(shortenerHandler.BulkCreate)),
	)
	mux.Handle(
		"GET /api/urls/qr/{code}",
		optionalAuth(http.HandlerFunc(shortenerHandler.QRByCode)),
	)
	mux.Handle(
		"GET /api/urls/qr/id/{id}",
		requireAuth(http.HandlerFunc(shortenerHandler.QRByID)),
	)
	mux.Handle(
		"PUT /api/urls/{id}/tags",
		requireAuth(http.HandlerFunc(shortenerHandler.UpdateLinkTags)),
	)

	mux.Handle(
		"GET /api/tags",
		requireAuth(http.HandlerFunc(shortenerHandler.ListTags)),
	)
	mux.Handle(
		"POST /api/tags",
		requireAuth(http.HandlerFunc(shortenerHandler.CreateTag)),
	)
	mux.Handle(
		"DELETE /api/tags/{id}",
		requireAuth(http.HandlerFunc(shortenerHandler.DeleteTag)),
	)

	mux.Handle(
		"POST /api/domains",
		requireAuth(http.HandlerFunc(domainHandler.Create)),
	)
	mux.Handle(
		"GET /api/domains",
		requireAuth(http.HandlerFunc(domainHandler.List)),
	)
	mux.Handle(
		"GET /api/domains/{id}",
		requireAuth(http.HandlerFunc(domainHandler.GetByID)),
	)
	mux.Handle(
		"POST /api/domains/{id}/verify",
		requireAuth(http.HandlerFunc(domainHandler.Verify)),
	)
	mux.Handle(
		"DELETE /api/domains/{id}",
		requireAuth(http.HandlerFunc(domainHandler.Delete)),
	)

	mux.Handle(
		"GET /api/analytics/overview",
		requireAuth(http.HandlerFunc(analyticsHandler.Overview)),
	)
	mux.Handle(
		"GET /api/analytics/links/{id}",
		requireAuth(http.HandlerFunc(analyticsHandler.LinkDetail)),
	)
	mux.Handle(
		"GET /api/analytics/live",
		requireAuth(http.HandlerFunc(analyticsHandler.LiveSnapshot)),
	)
	mux.Handle(
		"GET /api/analytics/stream",
		requireAuth(http.HandlerFunc(analyticsHandler.Stream)),
	)
	mux.Handle(
		"GET /api/analytics/export",
		requireAuth(http.HandlerFunc(analyticsHandler.ExportCSV)),
	)

	handler := httpx.Recover(logger)(
		httpx.RequestLogger(logger)(
			httpx.CORS(cfg.CORSAllowedOrigins)(mux),
		),
	)

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}
	// jalankan server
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
	logger.Info("server stopped")
}

type clickRecorderAdapter struct {
	svc    *analytics.Service
	logger *slog.Logger
}

func (a clickRecorderAdapter) RecordClick(ctx context.Context, meta shortener.ClickMeta) {
	if _, err := a.svc.RecordClick(ctx, analytics.RecordInput{
		ShortURLID:     meta.ShortURLID,
		OwnerID:        meta.OwnerID,
		Code:           meta.Code,
		DestinationURL: meta.DestinationURL,
		RedirectStatus: meta.RedirectStatus,
		ClientIP:       meta.ClientIP,
		UserAgent:      meta.UserAgent,
		Referrer:       meta.Referrer,
		RawQuery:       meta.RawQuery,
		CountryHeader:  meta.CountryHeader,
		CityHeader:     meta.CityHeader,
		ClickedAt:      meta.ClickedAt,
	}); err != nil {
		a.logger.Warn("failed to record click analytics", "code", meta.Code, "error", err)
	}
}
