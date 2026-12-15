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

func TestAuthDefaultsByEnv(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@db/x")
	t.Setenv("SECURE_COOKIES", "")
	t.Setenv("ALLOW_SIGNUP", "")
	for _, c := range []struct {
		env            string
		secure, signup bool
	}{{"dev", false, true}, {"prod", true, false}} {
		t.Setenv("APP_ENV", c.env)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SecureCookies != c.secure || cfg.AllowSignup != c.signup {
			t.Errorf("%s: secure=%v signup=%v", c.env, cfg.SecureCookies, cfg.AllowSignup)
		}
	}
	t.Setenv("ALLOW_SIGNUP", "true")
	if cfg, _ := Load(); !cfg.AllowSignup {
		t.Error("ALLOW_SIGNUP=true ignored in prod")
	}
}
