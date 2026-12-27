package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func newTestHandler() http.Handler {
	web := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app</html>")},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
	}
	return NewHandler(Deps{
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build: BuildInfo{Version: "test", Commit: "abc"},
		Web:   web,
	})
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHealthz(t *testing.T) {
	rec := get(t, newTestHandler(), "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID")
	}
}

func TestReadyz(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		name  string
		ready func(context.Context) error
		want  int
	}{
		{"no database", nil, http.StatusServiceUnavailable},
		{"database down", func(context.Context) error { return errors.New("down") }, http.StatusServiceUnavailable},
		{"database up", func(context.Context) error { return nil }, http.StatusOK},
	}
	for _, c := range cases {
		h := NewHandler(Deps{Log: logger, Ready: c.ready})
		if rec := get(t, h, "/readyz"); rec.Code != c.want {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.want)
		}
	}
}

func TestVersion(t *testing.T) {
	rec := get(t, newTestHandler(), "/api/v1/version")
	var b BuildInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if b.Version != "test" || b.Commit != "abc" {
		t.Fatalf("got %+v", b)
	}
}

func TestUnknownAPIRouteIsJSON404(t *testing.T) {
	rec := get(t, newTestHandler(), "/api/v1/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("content-type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestSPAFallback(t *testing.T) {
	rec := get(t, newTestHandler(), "/projects/HPM/plan")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("status = %d body = %q", rec.Code, rec.Body.String())
	}
}

func TestIndexIsRevalidated(t *testing.T) {
	for _, u := range []string{"/", "/projects/HPM/plan"} {
		rec := get(t, newTestHandler(), u)
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s: cache-control = %q, want no-cache", u, got)
		}
	}
}

func TestAssetsAreImmutable(t *testing.T) {
	rec := get(t, newTestHandler(), "/assets/app-1.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("cache-control = %q", rec.Header().Get("Cache-Control"))
	}
}
