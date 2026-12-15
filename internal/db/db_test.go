package db

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Integration tests. They need TEST_DATABASE_URL pointing at a superuser
// connection on a server where the test may create and drop databases.
// Skipped when unset, so `go test ./...` works without Postgres.
func testURL(t *testing.T) string {
	t.Helper()
	u := os.Getenv("TEST_DATABASE_URL")
	if u == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	return u
}

// dbURL creates an empty database for one test and returns a URL to it.
// TEST_DATABASE_URL must be in URL form (postgres://...).
func dbURL(t *testing.T) string {
	t.Helper()
	base := testURL(t)
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("hpm_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), base)
		if err != nil {
			return
		}
		defer c.Close(context.Background())
		_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func TestMigrateIsIdempotent(t *testing.T) {
	url := dbURL(t)
	ctx := context.Background()
	applied, err := Migrate(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) == 0 {
		t.Fatal("expected migrations to be applied on a fresh database")
	}
	again, err := Migrate(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("second run applied %v", again)
	}
}

func TestInTenantIsolation(t *testing.T) {
	url := dbURL(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, url); err != nil {
		t.Fatal(err)
	}

	// Seed two tenants as the owner, then connect as a non-owner role so RLS applies.
	owner, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	role := fmt.Sprintf("hpm_app_%d", time.Now().UnixNano())
	for _, q := range []string{
		`INSERT INTO tenant (id, slug, name) VALUES
		   ('11111111-1111-1111-1111-111111111111','acme','Acme'),
		   ('22222222-2222-2222-2222-222222222222','beta','Beta')`,
		`CREATE ROLE ` + role + ` LOGIN PASSWORD 'x'`,
		`GRANT USAGE ON SCHEMA app TO ` + role,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO ` + role,
	} {
		if _, err := owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = owner.Exec(context.Background(), `DROP OWNED BY `+role+`; DROP ROLE `+role) })

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.User, cfg.ConnConfig.Password = role, "x"
	app, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	const acme, beta = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	err = InTenant(ctx, app, acme, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO project (tenant_id, key, name, currency, reporting_currency)
		                        VALUES ($1, 'HPM', 'Hybrid PM', 'TRY', 'USD')`, acme)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	count := func(tenant string) int {
		var n int
		if err := InTenant(ctx, app, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM project`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(acme); n != 1 {
		t.Fatalf("acme sees %d projects, want 1", n)
	}
	if n := count(beta); n != 0 {
		t.Fatalf("beta sees %d projects, want 0", n)
	}

	// The tenant setting must not leak to the next transaction on the same connection.
	var n int
	if err := pgx.BeginFunc(ctx, app, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM project`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("rows visible outside InTenant: %d", n)
	}

	// Writing another tenant's row is refused.
	err = InTenant(ctx, app, beta, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO project (tenant_id, key, name, currency, reporting_currency)
		                        VALUES ($1, 'X1', 'x', 'TRY', 'USD')`, acme)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Fatalf("cross-tenant insert: got %v", err)
	}

	if err := InTenant(ctx, app, "", func(pgx.Tx) error { return nil }); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("empty tenant: got %v", err)
	}
}
