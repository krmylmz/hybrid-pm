package httpapi

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	apispec "github.com/krmylmz/hybrid-pm/api"
)

// Every route under /api/v1 must be in api/openapi.yaml and every
// documented operation must exist (FR-1001).
func TestOpenAPICoversRoutes(t *testing.T) {
	var code []byte
	for _, f := range []string{"api.go", "server.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		code = append(code, b...)
	}
	routes := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:h|self|mux\.Handle|mux\.HandleFunc)\("([A-Z]+) /api/v1(/[^"]*)"`).FindAllSubmatch(code, -1) {
		routes[string(m[1])+" "+string(m[2])] = true
	}
	documented := map[string]bool{}
	pathRe := regexp.MustCompile(`^  (/\S*):\s*$`)
	opRe := regexp.MustCompile(`^    (get|post|put|patch|delete):`)
	cur := ""
	for _, line := range strings.Split(string(apispec.OpenAPI), "\n") {
		if line == "components:" {
			break
		}
		if m := pathRe.FindStringSubmatch(line); m != nil {
			cur = m[1]
		} else if m := opRe.FindStringSubmatch(line); m != nil && cur != "" {
			documented[strings.ToUpper(m[1])+" "+cur] = true
		}
	}
	if len(routes) < 100 {
		t.Fatalf("found only %d routes; did the registration helpers change?", len(routes))
	}
	for r := range routes {
		if !documented[r] && r != "GET /openapi.yaml" {
			t.Errorf("route %s is not in api/openapi.yaml", r)
		}
	}
	for d := range documented {
		if !routes[d] {
			t.Errorf("api/openapi.yaml documents %s, which is not a route", d)
		}
	}
}

func TestOpenAPIServed(t *testing.T) {
	rec := get(t, newTestHandler(), "/api/v1/openapi.yaml")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "openapi: 3.1.0") {
		t.Fatalf("GET /api/v1/openapi.yaml: %d %.40q", rec.Code, rec.Body.String())
	}
}
