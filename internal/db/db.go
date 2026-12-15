// Package db owns the PostgreSQL connection pool and the tenant-scoped
// transaction helper. Every query on tenant data must go through InTenant so
// that row level security (ADR 0002) applies.
package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/krmylmz/hybrid-pm/internal/migrate"
	"github.com/krmylmz/hybrid-pm/migrations"
)

// Open creates a pool and verifies the connection.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: parse url: %w", err)
	}
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: open: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return pool, nil
}

// Migrate applies the embedded migrations using a short-lived connection.
// Run it with a role that owns the schema; the app pool should use a
// non-owner role so RLS is enforced.
func Migrate(ctx context.Context, url string) ([]string, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: parse migration url: %w", err)
	}
	sqlDB := stdlib.OpenDB(*cfg)
	defer sqlDB.Close()
	migs, err := migrate.Load(migrations.FS)
	if err != nil {
		return nil, err
	}
	return migrate.Up(ctx, sqlDB, migs)
}

// ErrNoTenant is returned when InTenant is called without a tenant id.
var ErrNoTenant = errors.New("db: tenant id required")

// InTenant runs fn in a transaction scoped to tenantID: it sets the
// transaction-local app.tenant_id that the RLS policies read. The
// transaction commits if fn returns nil and rolls back otherwise.
func InTenant(ctx context.Context, pool *pgxpool.Pool, tenantID string, fn func(pgx.Tx) error) error {
	if tenantID == "" {
		return ErrNoTenant
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// set_config(..., true) is transaction-local, like SET LOCAL, and
		// accepts a bind parameter (SET does not).
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
			return fmt.Errorf("db: set tenant: %w", err)
		}
		return fn(tx)
	})
}

// Ready reports whether the database answers within the context deadline.
func Ready(pool *pgxpool.Pool) func(context.Context) error {
	return func(ctx context.Context) error {
		return pool.Ping(ctx)
	}
}
