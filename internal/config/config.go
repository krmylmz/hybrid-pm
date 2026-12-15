// Package config loads runtime settings from environment variables.
// Keep the surface small: every new setting needs a sane default.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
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
	// SMTPURL configures outgoing e-mail (password reset, invitations):
	// smtp://user:pass@host:587 (STARTTLS), smtps://...:465 or
	// smtp+plain://localhost:1025 (dev relay). Empty: dev logs e-mails,
	// prod does not send them.
	SMTPURL string
	// MailFrom is the sender address. Required with SMTP_URL.
	MailFrom string
	// PublicURL is the external base URL for links in e-mails.
	// Default http://localhost:8080 in dev; required in prod with SMTP_URL.
	PublicURL string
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
		SMTPURL:              os.Getenv("SMTP_URL"),
		MailFrom:             os.Getenv("MAIL_FROM"),
		PublicURL:            os.Getenv("PUBLIC_URL"),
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
	if c.PublicURL == "" && c.Env == "dev" {
		if strings.HasPrefix(c.HTTPAddr, ":") {
			c.PublicURL = "http://localhost" + c.HTTPAddr
		} else {
			c.PublicURL = "http://" + c.HTTPAddr
		}
	}
	if c.SMTPURL != "" && c.MailFrom == "" {
		return c, fmt.Errorf("MAIL_FROM is required when SMTP_URL is set")
	}
	if c.SMTPURL != "" && c.PublicURL == "" {
		return c, fmt.Errorf("PUBLIC_URL is required when SMTP_URL is set (links in e-mails)")
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return c, fmt.Errorf("PUBLIC_URL must be an absolute http(s) URL, got %q", c.PublicURL)
		}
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
