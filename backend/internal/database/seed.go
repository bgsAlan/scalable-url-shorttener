package database

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// SeedOptions configures idempotent development/demo data seeding.
type SeedOptions struct {
	AppEnv          string
	DefaultPassword string
	AllowProduction bool
}

// SeedResult summarizes the records ensured by the seeder.
type SeedResult struct {
	UsersInserted int
	TagsInserted  int
	LinksInserted int
}

type seedUser struct {
	firstName string
	lastName  string
	email     string
	username  string
	role      string
}

type seedLink struct {
	ownerEmail string
	code       string
	url        string
	mode       string
	tagSlug    string
}

var defaultSeedUsers = []seedUser{
	{firstName: "Admin", lastName: "Ringkas", email: "admin@ringkas.local", username: "ringkas_admin", role: "admin"},
	{firstName: "Demo", lastName: "User", email: "demo@ringkas.local", username: "ringkas_demo", role: "user"},
}

var defaultSeedTags = []struct {
	name string
	slug string
}{
	{name: "Documentation", slug: "documentation"},
	{name: "Campaign", slug: "campaign"},
	{name: "Social", slug: "social"},
}

var defaultSeedLinks = []seedLink{
	{ownerEmail: "demo@ringkas.local", code: "demo-docs", url: "https://go.dev/doc/", mode: "custom", tagSlug: "documentation"},
	{ownerEmail: "demo@ringkas.local", code: "demo-pg", url: "https://www.postgresql.org/docs/", mode: "custom", tagSlug: "documentation"},
	{ownerEmail: "admin@ringkas.local", code: "demo-home", url: "https://example.com/ringkas", mode: "custom", tagSlug: "campaign"},
}

// Seed populates minimal, idempotent demo data inside a single transaction.
// It refuses to run in production unless AllowProduction is explicitly set.
func Seed(ctx context.Context, pool *pgxpool.Pool, opts SeedOptions) (SeedResult, error) {
	if strings.EqualFold(strings.TrimSpace(opts.AppEnv), "production") && !opts.AllowProduction {
		return SeedResult{}, errors.New("refusing to run database seeder in production environment")
	}

	password := strings.TrimSpace(opts.DefaultPassword)
	if len(password) < 8 {
		return SeedResult{}, errors.New("seed default password must be at least 8 characters")
	}

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return SeedResult{}, fmt.Errorf("hash seed password: %w", err)
	}
	passwordHash := string(hashBytes)

	var res SeedResult
	err = ExecTx(ctx, pool, func(tx pgx.Tx) error {
		userIDs := make(map[string]string, len(defaultSeedUsers))
		for _, u := range defaultSeedUsers {
			tag, execErr := tx.Exec(ctx, `
				INSERT INTO users (first_name, last_name, email, username, password_hash, role)
				VALUES ($1, $2, LOWER($3), LOWER($4), $5, $6)
				ON CONFLICT (email) DO NOTHING
			`, u.firstName, u.lastName, u.email, u.username, passwordHash, u.role)
			if execErr != nil {
				return fmt.Errorf("seed user %s: %w", u.email, execErr)
			}
			res.UsersInserted += int(tag.RowsAffected())

			var id string
			if qErr := tx.QueryRow(ctx, `SELECT id FROM users WHERE email = LOWER($1)`, u.email).Scan(&id); qErr != nil {
				return fmt.Errorf("lookup seeded user %s: %w", u.email, qErr)
			}
			userIDs[u.email] = id
		}

		demoUserID := userIDs["demo@ringkas.local"]
		tagIDs := make(map[string]string, len(defaultSeedTags))
		for _, t := range defaultSeedTags {
			ct, execErr := tx.Exec(ctx, `
				INSERT INTO tags (user_id, name, slug)
				VALUES ($1, $2, LOWER($3))
				ON CONFLICT (user_id, LOWER(slug)) DO NOTHING
			`, demoUserID, t.name, t.slug)
			if execErr != nil {
				return fmt.Errorf("seed tag %s: %w", t.slug, execErr)
			}
			res.TagsInserted += int(ct.RowsAffected())

			var id string
			if qErr := tx.QueryRow(ctx, `SELECT id FROM tags WHERE user_id = $1 AND LOWER(slug) = LOWER($2)`, demoUserID, t.slug).Scan(&id); qErr != nil {
				return fmt.Errorf("lookup seeded tag %s: %w", t.slug, qErr)
			}
			tagIDs[t.slug] = id
		}

		for _, l := range defaultSeedLinks {
			ownerID := userIDs[l.ownerEmail]
			ct, execErr := tx.Exec(ctx, `
				INSERT INTO short_urls (user_id, code, original_url, normalized_url, mode, is_active, redirect_code)
				SELECT $1, $2, $3, $3, $4, TRUE, 302
				WHERE NOT EXISTS (
					SELECT 1 FROM short_urls WHERE domain_id IS NULL AND LOWER(code) = LOWER($2)
				)
			`, ownerID, l.code, l.url, l.mode)
			if execErr != nil {
				return fmt.Errorf("seed short url %s: %w", l.code, execErr)
			}
			res.LinksInserted += int(ct.RowsAffected())

			if l.ownerEmail == "demo@ringkas.local" && l.tagSlug != "" {
				var shortURLID string
				if qErr := tx.QueryRow(ctx, `SELECT id FROM short_urls WHERE domain_id IS NULL AND LOWER(code) = LOWER($1)`, l.code).Scan(&shortURLID); qErr == nil {
					_, _ = tx.Exec(ctx, `
						INSERT INTO short_url_tags (short_url_id, tag_id)
						VALUES ($1, $2)
						ON CONFLICT (short_url_id, tag_id) DO NOTHING
					`, shortURLID, tagIDs[l.tagSlug])
				}
			}
		}

		return nil
	})
	if err != nil {
		return SeedResult{}, err
	}
	return res, nil
}
