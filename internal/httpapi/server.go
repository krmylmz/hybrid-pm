// Package httpapi wires the HTTP surface: the versioned REST API under /api/v1
// and the embedded single-page app for every other path.
package httpapi

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	apispec "github.com/krmylmz/hybrid-pm/api"
	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/mail"
	"github.com/krmylmz/hybrid-pm/internal/project"
)

// BuildInfo is reported by GET /api/v1/version.
type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

type Deps struct {
	Log   *slog.Logger
	Build BuildInfo
	Web   fs.FS // built SPA (index.html + assets); may be empty in dev
	// Ready checks dependencies (the database) for GET /readyz.
	// Nil means "no database configured" and /readyz reports 503.
	Ready func(context.Context) error
	// Pool is the application database pool. Nil = no database: the
	// tenant API answers 503.
	Pool *pgxpool.Pool
	// SecureCookies sets the Secure flag on the session cookie (HTTPS only).
	SecureCookies bool
	// AllowSignup enables POST /api/v1/auth/signup (creates a new organization).
	AllowSignup bool
	// ClientIPHeader names the header a trusted reverse proxy sets to the
	// caller's IP (X-Forwarded-For, X-Real-IP). Empty = use the TCP peer.
	ClientIPHeader string
	// Mail sends password reset and invitation e-mails. Nil = log them (dev).
	Mail mail.Sender
	// PublicURL is the external base URL used in e-mailed links, e.g.
	// https://pm.example.com. Never derived from the request Host header.
	PublicURL string
	// RateLimits overrides DefaultRateLimits (tests only).
	RateLimits *RateLimits
	// PasswordParams overrides the Argon2id cost (tests only); nil = auth.DefaultParams.
	PasswordParams *auth.Params
}

// NewHandler returns the root handler with middleware applied.
func NewHandler(d Deps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	// /healthz = the process is up (liveness); /readyz = it can serve traffic,
	// i.e. the database answers (readiness, used by load balancers and deploys).
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if d.Ready == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "no_database"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.Ready(ctx); err != nil {
			d.Log.Warn("readiness check failed", "err", err, "req_id", RequestID(r.Context()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database_unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /api/v1/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.Build)
	})
	// The API description (FR-1001); public, like the version.
	mux.HandleFunc("GET /api/v1/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(apispec.OpenAPI)
	})
	if d.Pool != nil {
		authSvc := auth.NewService(d.Pool)
		if d.PasswordParams != nil {
			authSvc.Params = *d.PasswordParams
		}
		a := &api{
			log:           d.Log,
			auth:          authSvc,
			projects:      &project.Service{Pool: d.Pool},
			secureCookies: d.SecureCookies,
			allowSignup:   d.AllowSignup,

			clientIPHeader: d.ClientIPHeader,
			mail:           d.Mail,
			publicURL:      d.PublicURL,
		}
		if a.mail == nil {
			a.mail = mail.Log{Log: d.Log}
		}
		limits := DefaultRateLimits
		if d.RateLimits != nil {
			limits = *d.RateLimits
		}
		a.setLimits(limits)
		a.routes(mux)
	} else {
		noDB := func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusServiceUnavailable, "no_database", "this server runs without a database")
		}
		for _, p := range []string{"/api/v1/auth/", "/api/v1/projects", "/api/v1/projects/", "/api/v1/work-items/",
			"/api/v1/dependencies/", "/api/v1/users", "/api/v1/users/", "/api/v1/baselines/",
			"/api/v1/resources", "/api/v1/resources/", "/api/v1/rate-cards", "/api/v1/rate-cards/", "/api/v1/gantt",
			"/api/v1/fx-rates", "/api/v1/fx-rates/",
			"/api/v1/portfolios", "/api/v1/portfolios/",
			"/api/v1/timesheet", "/api/v1/timesheet/", "/api/v1/my-work", "/api/v1/calendars", "/api/v1/calendars/", "/api/v1/leaves", "/api/v1/leaves/", "/api/v1/capacity", "/api/v1/team-calendar", "/api/v1/reports/", "/api/v1/time-entries", "/api/v1/time-entries/",
			"/api/v1/time-approvals", "/api/v1/time-periods", "/api/v1/time-periods/", "/api/v1/time-policy", "/api/v1/billings/", "/api/v1/cost-entries/", "/api/v1/budget-lines/", "/api/v1/sprints/",
			"/api/v1/comments/", "/api/v1/attachments/", "/api/v1/checklist/",
			"/api/v1/notifications", "/api/v1/notifications/", "/api/v1/notification-prefs",
			"/api/v1/api-tokens", "/api/v1/api-tokens/", "/api/v1/service-accounts"} {
			mux.HandleFunc(p, noDB)
		}
	}
	// Unknown API routes must return JSON 404, never the SPA shell.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	mux.Handle("/", spaHandler(d.Web))

	var h http.Handler = mux
	h = requireJSON(h)
	h = logRequests(d.Log, h)
	h = recoverPanics(d.Log, h)
	h = requestID(h)
	return h
}

// spaHandler serves static files and falls back to index.html so that
// client-side routes (e.g. /projects/HPM/plan) work on reload.
func spaHandler(web fs.FS) http.Handler {
	if web == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web build not embedded", http.StatusNotFound)
		})
	}
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(web, p); err != nil {
			if _, err := fs.Stat(web, "index.html"); err != nil {
				http.Error(w, "web build not embedded", http.StatusNotFound)
				return
			}
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			// index.html (and the SPA fallback) names the current hashed assets:
			// always revalidate it, or a browser keeps showing the old build after an update.
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var e apiError
	e.Error.Code, e.Error.Message = code, msg
	writeJSON(w, status, e)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
