package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationAdvisoryLockID prevents concurrent app replicas from running migrations simultaneously.
const migrationAdvisoryLockID int64 = 748291038472910

// PoolConfig configures PostgreSQL connection pooling behavior.
type PoolConfig struct {
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
}

// DefaultPoolConfig returns production-sensible pooling defaults.
func DefaultPoolConfig() PoolConfig {
	return PoolConfig{
		MaxConns:          25,
		MinConns:          2,
		MaxConnLifetime:   30 * time.Minute,
		MaxConnIdleTime:   5 * time.Minute,
		HealthCheckPeriod: 1 * time.Minute,
	}
}

// Validate checks that connection pool settings are internally consistent.
func (c PoolConfig) Validate() error {
	if c.MaxConns < 1 {
		return errors.New("db max conns must be at least 1")
	}
	if c.MinConns < 0 {
		return errors.New("db min conns cannot be negative")
	}
	if c.MinConns > c.MaxConns {
		return fmt.Errorf("db min conns (%d) cannot exceed max conns (%d)", c.MinConns, c.MaxConns)
	}
	if c.MaxConnLifetime <= 0 {
		return errors.New("db max conn lifetime must be positive")
	}
	if c.MaxConnIdleTime <= 0 {
		return errors.New("db max conn idle time must be positive")
	}
	if c.HealthCheckPeriod <= 0 {
		return errors.New("db health check period must be positive")
	}
	return nil
}

// MigrationFile represents an embedded SQL migration file and its SHA-256 checksum.
type MigrationFile struct {
	Version  string
	Checksum string
	SQL      string
}

// MigrationState reports whether a migration has been applied and when.
type MigrationState struct {
	Version   string
	Checksum  string
	Applied   bool
	AppliedAt *time.Time
}

func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return NewPoolWithConfig(ctx, databaseURL, DefaultPoolConfig())
}

func NewPoolWithConfig(ctx context.Context, databaseURL string, poolCfg PoolConfig) (*pgxpool.Pool, error) {
	if err := poolCfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid pool config: %w", err)
	}

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	cfg.MaxConns = poolCfg.MaxConns
	cfg.MinConns = poolCfg.MinConns
	cfg.MaxConnLifetime = poolCfg.MaxConnLifetime
	cfg.MaxConnIdleTime = poolCfg.MaxConnIdleTime
	cfg.HealthCheckPeriod = poolCfg.HealthCheckPeriod

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return pool, nil
}

// LoadMigrations reads and sorts all *.sql files from files, computing SHA-256 checksums.
func LoadMigrations(files fs.FS) ([]MigrationFile, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations dir: %w", err)
	}

	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	out := make([]MigrationFile, 0, len(names))
	for _, name := range names {
		sqlBytes, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		out = append(out, MigrationFile{
			Version:  name,
			Checksum: ChecksumSQL(sqlBytes),
			SQL:      string(sqlBytes),
		})
	}
	return out, nil
}

// ChecksumSQL computes the SHA-256 hex digest of a migration file.
// CRLF line endings are normalized to LF so Windows/Linux checkouts produce identical hashes.
func ChecksumSQL(raw []byte) string {
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// Migrate applies all embedded *.sql files in lexical order under a PostgreSQL advisory lock,
// tracking applied versions and SHA-256 checksums in schema_migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool, files fs.FS) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationAdvisoryLockID); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrationAdvisoryLockID)
	}()

	const createTableSQL = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			checksum TEXT,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`
	if _, err := conn.Exec(ctx, createTableSQL); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}
	if _, err := conn.Exec(ctx, `ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum TEXT`); err != nil {
		return fmt.Errorf("ensure schema_migrations checksum column: %w", err)
	}

	migrationsList, err := LoadMigrations(files)
	if err != nil {
		return err
	}

	for _, m := range migrationsList {
		var existingChecksum *string
		err := conn.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version = $1`, m.Version).Scan(&existingChecksum)
		if err == nil {
			if existingChecksum == nil || *existingChecksum == "" {
				_, _ = conn.Exec(ctx, `UPDATE schema_migrations SET checksum = $2 WHERE version = $1`, m.Version, m.Checksum)
			} else if *existingChecksum != m.Checksum {
				return fmt.Errorf("migration %s checksum mismatch: applied=%s current=%s (do not edit applied migrations; add a new file)", m.Version, *existingChecksum, m.Checksum)
			}
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("check migration %s: %w", m.Version, err)
		}

		err = ExecTx(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, m.SQL); err != nil {
				return fmt.Errorf("execute migration %s: %w", m.Version, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`, m.Version, m.Checksum); err != nil {
				return fmt.Errorf("record migration %s: %w", m.Version, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// MigrationStatus returns the applied/pending state of every embedded migration file.
func MigrationStatus(ctx context.Context, pool *pgxpool.Pool, files fs.FS) ([]MigrationState, error) {
	migrationsList, err := LoadMigrations(files)
	if err != nil {
		return nil, err
	}

	var tableExists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&tableExists); err != nil {
		return nil, fmt.Errorf("check schema_migrations table: %w", err)
	}

	type appliedInfo struct {
		checksum  string
		appliedAt time.Time
	}
	applied := make(map[string]appliedInfo)

	if tableExists {
		var hasChecksum bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM information_schema.columns
				WHERE table_schema = current_schema()
				  AND table_name = 'schema_migrations'
				  AND column_name = 'checksum'
			)
		`).Scan(&hasChecksum); err != nil {
			return nil, fmt.Errorf("check schema_migrations checksum column: %w", err)
		}

		query := `SELECT version, ''::text, applied_at FROM schema_migrations`
		if hasChecksum {
			query = `SELECT version, COALESCE(checksum, ''), applied_at FROM schema_migrations`
		}
		rows, err := pool.Query(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("query schema_migrations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var v, c string
			var ts time.Time
			if err := rows.Scan(&v, &c, &ts); err != nil {
				return nil, fmt.Errorf("scan schema_migrations row: %w", err)
			}
			applied[v] = appliedInfo{checksum: c, appliedAt: ts}
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate schema_migrations rows: %w", err)
		}
	}

	states := make([]MigrationState, 0, len(migrationsList))
	for _, m := range migrationsList {
		st := MigrationState{
			Version:  m.Version,
			Checksum: m.Checksum,
		}
		if info, ok := applied[m.Version]; ok {
			t := info.appliedAt
			st.Applied = true
			st.AppliedAt = &t
		}
		states = append(states, st)
	}
	return states, nil
}
