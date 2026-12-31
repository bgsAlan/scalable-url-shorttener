package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"scalable-url-shortener/backend/migrations"
)

type fakeTx struct {
	committed  bool
	rolledBack bool
	commitErr  error
}

func (f *fakeTx) Commit(context.Context) error {
	f.committed = true
	return f.commitErr
}

func (f *fakeTx) Rollback(context.Context) error {
	f.rolledBack = true
	return nil
}

type fakeBeginner struct {
	tx       *fakeTx
	beginErr error
}

func (b *fakeBeginner) BeginTx(context.Context) (Tx, error) {
	if b.beginErr != nil {
		return nil, b.beginErr
	}
	return b.tx, nil
}

func TestPoolConfigValidation(t *testing.T) {
	valid := DefaultPoolConfig()
	if err := valid.Validate(); err != nil {
		t.Fatalf("default pool config must be valid, got: %v", err)
	}

	cases := []struct {
		name string
		cfg  PoolConfig
	}{
		{"zero max conns", PoolConfig{MaxConns: 0, MinConns: 0, MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, HealthCheckPeriod: time.Minute}},
		{"negative min conns", PoolConfig{MaxConns: 5, MinConns: -1, MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, HealthCheckPeriod: time.Minute}},
		{"min exceeds max", PoolConfig{MaxConns: 5, MinConns: 6, MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, HealthCheckPeriod: time.Minute}},
		{"zero lifetime", PoolConfig{MaxConns: 5, MinConns: 1, MaxConnLifetime: 0, MaxConnIdleTime: time.Minute, HealthCheckPeriod: time.Minute}},
		{"zero idle time", PoolConfig{MaxConns: 5, MinConns: 1, MaxConnLifetime: time.Minute, MaxConnIdleTime: 0, HealthCheckPeriod: time.Minute}},
		{"zero health check", PoolConfig{MaxConns: 5, MinConns: 1, MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, HealthCheckPeriod: 0}},
	}
	for _, tc := range cases {
		if err := tc.cfg.Validate(); err == nil {
			t.Fatalf("expected error for %s", tc.name)
		}
	}
}

func TestWithTxLifecycle(t *testing.T) {
	ctx := context.Background()

	// Commit on nil error
	tx1 := &fakeTx{}
	if err := WithTx(ctx, &fakeBeginner{tx: tx1}, func(Tx) error { return nil }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !tx1.committed || tx1.rolledBack {
		t.Fatalf("expected commit only, got committed=%v rolledBack=%v", tx1.committed, tx1.rolledBack)
	}

	// Rollback on returned error
	tx2 := &fakeTx{}
	sentinel := errors.New("boom")
	if err := WithTx(ctx, &fakeBeginner{tx: tx2}, func(Tx) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if tx2.committed || !tx2.rolledBack {
		t.Fatalf("expected rollback only, got committed=%v rolledBack=%v", tx2.committed, tx2.rolledBack)
	}

	// Rollback and re-panic on panic
	tx3 := &fakeTx{}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic to propagate")
			}
		}()
		_ = WithTx(ctx, &fakeBeginner{tx: tx3}, func(Tx) error { panic("kaboom") })
	}()
	if tx3.committed || !tx3.rolledBack {
		t.Fatalf("expected rollback on panic, got committed=%v rolledBack=%v", tx3.committed, tx3.rolledBack)
	}

	// Begin error returned cleanly
	beginErr := errors.New("pool exhausted")
	if err := WithTx(ctx, &fakeBeginner{beginErr: beginErr}, func(Tx) error { return nil }); !errors.Is(err, beginErr) {
		t.Fatalf("expected beginErr, got %v", err)
	}
}

func TestEmbeddedMigrationsIntegrity(t *testing.T) {
	list, err := LoadMigrations(migrations.Files)
	if err != nil {
		t.Fatalf("load migrations failed: %v", err)
	}
	if len(list) < 20 {
		t.Fatalf("expected at least 20 migrations, got %d", len(list))
	}

	seen := make(map[string]struct{}, len(list))
	for i, m := range list {
		expectedPrefix := fmt.Sprintf("%06d_", i+1)
		if !strings.HasPrefix(m.Version, expectedPrefix) {
			t.Fatalf("migration %d (%s) expected prefix %s", i, m.Version, expectedPrefix)
		}
		if strings.TrimSpace(m.SQL) == "" {
			t.Fatalf("migration %s is empty", m.Version)
		}
		if len(m.Checksum) != 64 {
			t.Fatalf("migration %s has invalid sha256 checksum length %d", m.Version, len(m.Checksum))
		}
		if _, dup := seen[m.Version]; dup {
			t.Fatalf("duplicate migration version: %s", m.Version)
		}
		seen[m.Version] = struct{}{}
	}
}

func TestChecksumNormalizesCRLF(t *testing.T) {
	lf := ChecksumSQL([]byte("SELECT 1;\nSELECT 2;\n"))
	crlf := ChecksumSQL([]byte("SELECT 1;\r\nSELECT 2;\r\n"))
	if lf != crlf {
		t.Fatalf("expected LF and CRLF checksums to match: %s != %s", lf, crlf)
	}
}

func TestSeedRefusesProduction(t *testing.T) {
	if _, err := Seed(context.Background(), nil, SeedOptions{
		AppEnv:          "production",
		DefaultPassword: "StrongPassword123!",
		AllowProduction: false,
	}); err == nil {
		t.Fatal("expected Seed to refuse production environment")
	}

	if _, err := Seed(context.Background(), nil, SeedOptions{
		AppEnv:          "development",
		DefaultPassword: "short",
	}); err == nil {
		t.Fatal("expected Seed to reject short password")
	}
}
