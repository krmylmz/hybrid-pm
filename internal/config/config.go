// Package config loads runtime settings from environment variables.
// Keep the surface small: every new setting needs a sane default.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Env         string // "dev" | "prod"
	HTTPAddr    string // listen address, e.g. ":8080"
	DatabaseURL string // app connection; in prod a NON-owner role so RLS applies
	// MigrationDatabaseURL is used to apply migrations (a schema-owner role).
	// Defaults to DatabaseURL.
	MigrationDatabaseURL string
	MigrateOnStart       bool          // apply pending migrations at start-up
	ShutdownTimeout      time.Duration // graceful shutdown window
	// SecureCookies marks the session cookie Secure (HTTPS only).
	// Default: true in prod, false in dev.
	SecureCookies bool
	// AllowSignup lets anyone create a new organization via the API.
	// Default: true in dev, false in prod (enable once to bootstrap).
	AllowSignup bool
	// ClientIPHeader names the header a trusted reverse proxy sets to the
	// caller's IP (e.g. X-Forwarded-For), used for sign-in rate limits.
	// Empty (default) = the server is reached directly; use the TCP peer.
	// Set it ONLY behind a proxy that overwrites/appends the header,
	// otherwise clients can forge their IP.
	ClientIPHeader string
}

func Load() (Config, error) {
	c := Config{
		Env:                  getenv("APP_ENV", "dev"),
		HTTPAddr:             getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:          os.Getenv("DATABASE_URL"),
		MigrationDatabaseURL: os.Getenv("MIGRATION_DATABASE_URL"),
		MigrateOnStart:       getenv("MIGRATE_ON_START", "true") == "true",
		ShutdownTimeout:      15 * time.Second,
		ClientIPHeader:       os.Getenv("CLIENT_IP_HEADER"),
	}
	c.SecureCookies = getenv("SECURE_COOKIES", strconv.FormatBool(c.Env == "prod")) == "true"
	c.AllowSignup = getenv("ALLOW_SIGNUP", strconv.FormatBool(c.Env != "prod")) == "true"
	if c.MigrationDatabaseURL == "" {
		c.MigrationDatabaseURL = c.DatabaseURL
	}
	if v := os.Getenv("SHUTDOWN_TIMEOUT_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return c, fmt.Errorf("SHUTDOWN_TIMEOUT_SECONDS must be a positive integer, got %q", v)
		}
		c.ShutdownTimeout = time.Duration(n) * time.Second
	}
	if c.Env != "dev" && c.Env != "prod" {
		return c, fmt.Errorf("APP_ENV must be dev or prod, got %q", c.Env)
	}
	if c.Env == "prod" && c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required when APP_ENV=prod")
	}
	return c, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
