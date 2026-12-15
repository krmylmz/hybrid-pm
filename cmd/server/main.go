// Command server runs the Hybrid PM HTTP server: REST API + embedded web app.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/krmylmz/hybrid-pm/internal/config"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/httpapi"
	"github.com/krmylmz/hybrid-pm/internal/mail"
	"github.com/krmylmz/hybrid-pm/internal/project"
	"github.com/krmylmz/hybrid-pm/web"
)

// Set at build time: -ldflags "-X main.version=... -X main.commit=..."
var (
	version = "dev"
	commit  = "none"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var handler slog.Handler = slog.NewTextHandler(os.Stdout, nil)
	if cfg.Env == "prod" {
		handler = slog.NewJSONHandler(os.Stdout, nil)
	}
	log := slog.New(handler)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var ready func(context.Context) error
	var pool *pgxpool.Pool
	if cfg.DatabaseURL == "" {
		log.Warn("DATABASE_URL not set: running without a database (dev only); /readyz reports 503")
	} else {
		if cfg.MigrateOnStart {
			applied, err := db.Migrate(ctx, cfg.MigrationDatabaseURL)
			if err != nil {
				return err
			}
			log.Info("migrations", "applied", applied)
		}
		pool, err = db.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		ready = db.Ready(pool)
	}

	var sender mail.Sender
	switch {
	case cfg.SMTPURL != "":
		if sender, err = mail.NewSMTP(cfg.SMTPURL, cfg.MailFrom); err != nil {
			return err
		}
	case cfg.Env == "prod":
		log.Warn("SMTP_URL not set: password reset and invitation e-mails are not sent")
		sender = mail.Disabled{Log: log}
	default:
		log.Info("SMTP_URL not set: e-mails are written to the log (dev)")
		sender = mail.Log{Log: log}
	}

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.NewHandler(httpapi.Deps{
			Log:   log,
			Build: httpapi.BuildInfo{Version: version, Commit: commit},
			Web:   web.Dist(),
			Ready: ready,
			Pool:  pool,

			SecureCookies: cfg.SecureCookies,
			AllowSignup:   cfg.AllowSignup,

			ClientIPHeader: cfg.ClientIPHeader,
			Mail:           sender,
			PublicURL:      cfg.PublicURL,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Notification e-mail and reminders (FR-902, FR-904). Prod without SMTP
	// keeps e-mails queued instead of marking them sent.
	if pool != nil {
		jobMail := sender
		if _, off := sender.(mail.Disabled); off {
			jobMail = nil
		}
		jobs := &project.Service{Pool: pool}
		go jobs.RunJobs(ctx, log, jobMail, cfg.PublicURL, time.Minute)
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
		close(errc)
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(sctx)
}
