package config

import "testing"

func TestDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("DATABASE_URL", "postgres://app@db/x")
	t.Setenv("MIGRATION_DATABASE_URL", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Env != "dev" || c.HTTPAddr != ":8080" || !c.MigrateOnStart {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.MigrationDatabaseURL != c.DatabaseURL {
		t.Fatal("migration url should default to DATABASE_URL")
	}
}

func TestProdRequiresDatabase(t *testing.T) {
	t.Setenv("APP_ENV", "prod")
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("want error")
	}
}

func TestRejectsBadValues(t *testing.T) {
	t.Setenv("APP_ENV", "staging")
	if _, err := Load(); err == nil {
		t.Fatal("want error for APP_ENV")
	}
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SHUTDOWN_TIMEOUT_SECONDS", "abc")
	if _, err := Load(); err == nil {
		t.Fatal("want error for SHUTDOWN_TIMEOUT_SECONDS")
	}
}
