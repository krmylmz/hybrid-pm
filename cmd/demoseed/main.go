// Command demoseed fills a database with a consistent demo organization that
// shows every feature: 4 projects imported from MS Project XML, 4 from Jira
// CSV, 4 hybrid projects built through the API (plus an archived one),
// people, roles, rates, FX, calendars, leave, months of time entries with
// approvals, month-end close, overtime, budgets, baselines, earned value,
// sprints, hakediş, business trips, comments and help requests.
//
// Everything goes through the real HTTP API in-process (same validation,
// hooks and audit as the web app). Only history that the API can record
// only "today" (burn-down days, percent-complete history, sprint start/close
// times, when baselines were taken) is back-dated with SQL afterwards, inside
// db.InTenant. Dates are relative to -today (default: the current date), so
// a fresh seed always looks current. See docs/demo-data.md.
//
//	make demo                                   # DATABASE_URL, an empty database
//	go run ./cmd/demoseed -files ./demo-files   # also keep the imported XML/CSV
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/config"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/httpapi"
)

func main() {
	slug := flag.String("tenant", "demo", "organization slug to create (must not exist)")
	password := flag.String("password", "Demo.2026!", "password of every demo user")
	todayFlag := flag.String("today", "", "pretend today is this date (YYYY-MM-DD); default: the current date")
	files := flag.String("files", "", "also write the generated MS Project XML and Jira CSV files to this folder")
	flag.Parse()

	today := time.Now().UTC().Truncate(24 * time.Hour)
	if *todayFlag != "" {
		t, err := time.Parse(time.DateOnly, *todayFlag)
		if err != nil {
			exit("bad -today: %v", err)
		}
		today = t
	}
	cfg, err := config.Load()
	if err != nil {
		exit("config: %v", err)
	}
	if cfg.DatabaseURL == "" {
		exit("DATABASE_URL is not set")
	}
	ctx := context.Background()
	if _, err := db.Migrate(ctx, cfg.MigrationDatabaseURL); err != nil {
		exit("migrate: %v", err)
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		exit("database: %v", err)
	}
	defer pool.Close()

	s := newSeeder(ctx, pool, options{slug: *slug, password: *password, today: today, filesDir: *files, out: os.Stdout})
	start := time.Now()
	if err := s.seed(); err != nil {
		exit("%v", err)
	}
	fmt.Printf("\nDemo organization %q ready in %s (today = %s).\n", *slug, time.Since(start).Round(time.Second), today.Format(time.DateOnly))
	fmt.Printf("Sign in with organization %q, any user below and password %q:\n", *slug, *password)
	for _, p := range people {
		if p.invited {
			continue
		}
		note := ""
		if p.blocked != "" {
			note = "  (blocked)"
		}
		fmt.Printf("  %-26s %-8s %s%s\n", p.email(), p.role, p.name, note)
	}
}

type options struct {
	slug, password string
	today          time.Time
	filesDir       string
	out            io.Writer
	passwordParams *auth.Params // nil = production cost
}

func newSeeder(ctx context.Context, pool *pgxpool.Pool, o options) *seeder {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	many := 1 << 30
	h := httpapi.NewHandler(httpapi.Deps{
		Log: log, Pool: pool, AllowSignup: true, Ready: db.Ready(pool), PasswordParams: o.passwordParams,
		RateLimits: &httpapi.RateLimits{LoginFailuresPerIP: many, LoginFailuresPerAccount: many, LoginWindow: time.Minute,
			SignupsPerIP: many, SignupWindow: time.Minute, ResetRequestsPerIP: many, ResetRequestsPerAccount: many,
			ResetWindow: time.Minute, TokenFailuresPerIP: many},
	})
	if o.out == nil {
		o.out = io.Discard
	}
	return &seeder{h: h, pool: pool, ctx: ctx, slug: o.slug, password: o.password, today: o.today, filesDir: o.filesDir, out: o.out,
		users: map[string]*user{}, projects: map[string]*proj{}}
}

// seedError carries a failure out of the seeding steps (see fatal).
type seedError struct{ msg string }

// seed runs every step; the first failed API call or query stops it.
func (s *seeder) seed() (err error) {
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(seedError)
			if !ok {
				panic(r)
			}
			err = fmt.Errorf("%s", se.msg)
		}
	}()
	s.run()
	return nil
}

// fatal stops the run: seed turns it into an error.
func fatal(format string, args ...any) {
	panic(seedError{fmt.Sprintf(format, args...)})
}

func exit(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "demoseed: "+format+"\n", args...)
	os.Exit(1)
}

func (s *seeder) step(format string, args ...any) {
	fmt.Fprintf(s.out, "• "+format+"\n", args...)
}

func (s *seeder) printf(format string, args ...any) {
	fmt.Fprintf(s.out, format, args...)
}
