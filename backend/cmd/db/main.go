package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"scalable-url-shortener/backend/internal/config"
	"scalable-url-shortener/backend/internal/database"
	"scalable-url-shortener/backend/migrations"
)

func main() {
	action := flag.String("action", "seed", "Database command: migrate | status | seed")
	seedPassword := flag.String("password", "RingkasDev123!", "Default password for seeded demo accounts (dev only)")
	allowProd := flag.Bool("allow-prod", false, "Explicitly allow seeding when APP_ENV=production")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := database.NewPoolWithConfig(ctx, cfg.DatabaseURL, database.PoolConfig{
		MaxConns:          cfg.DBMaxConns,
		MinConns:          cfg.DBMinConns,
		MaxConnLifetime:   cfg.DBMaxConnLifetime,
		MaxConnIdleTime:   cfg.DBMaxConnIdleTime,
		HealthCheckPeriod: cfg.DBHealthCheckPeriod,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect database: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	switch *action {
	case "migrate":
		if err := database.Migrate(ctx, pool, migrations.Files); err != nil {
			fmt.Fprintf(os.Stderr, "migrate failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("migrations applied successfully")

	case "status":
		states, err := database.MigrationStatus(ctx, pool, migrations.Files)
		if err != nil {
			fmt.Fprintf(os.Stderr, "migration status failed: %v\n", err)
			os.Exit(1)
		}
		for _, s := range states {
			state := "pending"
			if s.Applied {
				state = "applied"
			}
			fmt.Printf("[%s] %s  sha256=%s\n", state, s.Version, s.Checksum[:12])
		}

	case "seed":
		if err := database.Migrate(ctx, pool, migrations.Files); err != nil {
			fmt.Fprintf(os.Stderr, "migrate before seed failed: %v\n", err)
			os.Exit(1)
		}
		res, err := database.Seed(ctx, pool, database.SeedOptions{
			AppEnv:          cfg.AppEnv,
			DefaultPassword: *seedPassword,
			AllowProduction: *allowProd,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("seed completed: users=%d tags=%d links=%d\n", res.UsersInserted, res.TagsInserted, res.LinksInserted)

	default:
		fmt.Fprintf(os.Stderr, "unknown action %q (use: migrate | status | seed)\n", *action)
		os.Exit(1)
	}
}
