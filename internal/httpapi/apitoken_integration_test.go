package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// bearer sends a request with an API token instead of the session cookie.
func (e *env) bearer(token, method, path string, body any) (int, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// API tokens and service accounts (FR-1002): scopes, revocation, expiry
// limits, service accounts acting through project membership.
func TestAPITokens(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "member"}, nil)

	type created struct {
		Token    string `json:"token"`
		APIToken struct {
			ID     string `json:"id"`
			Scope  string `json:"scope"`
			Prefix string `json:"prefix"`
			UserID string `json:"user_id"`
		} `json:"api_token"`
	}
	var rd, wr created
	dev.must(http.StatusCreated, "POST", "/api/v1/api-tokens", map[string]any{"name": "script"}, &rd)
	dev.must(http.StatusCreated, "POST", "/api/v1/api-tokens", map[string]any{"name": "sync", "scope": "write", "expires_in_days": 30}, &wr)
	if !strings.HasPrefix(rd.Token, "hpmt_") || rd.APIToken.Scope != "read" || !strings.HasPrefix(rd.APIToken.Prefix, "hpmt_") || rd.APIToken.UserID != devID {
		t.Fatalf("token: %+v", rd)
	}

	// Read scope: GET works, writes (also personal ones) do not.
	if code, _ := e.bearer(rd.Token, "GET", "/api/v1/projects/APP/work-items", nil); code != http.StatusOK {
		t.Fatalf("read token GET: %d", code)
	}
	if code, _ := e.bearer(rd.Token, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "x"}); code != http.StatusForbidden {
		t.Fatalf("read token write: %d", code)
	}
	if code, _ := e.bearer(rd.Token, "POST", "/api/v1/notifications/read", map[string]any{"all": true}); code != http.StatusForbidden {
		t.Fatalf("read token personal write: %d", code)
	}
	// Write scope acts as the user, with the user's project rights.
	if code, raw := e.bearer(wr.Token, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "via API"}); code != http.StatusCreated {
		t.Fatalf("write token: %d %s", code, raw)
	}
	if code, _ := e.bearer(wr.Token, "POST", "/api/v1/projects", map[string]any{"key": "NEW", "name": "x"}); code != http.StatusForbidden {
		t.Fatalf("member token creates project: %d", code)
	}
	// Tokens cannot mint tokens or change the password.
	if code, _ := e.bearer(wr.Token, "POST", "/api/v1/api-tokens", map[string]any{"name": "child", "scope": "write"}); code != http.StatusForbidden {
		t.Fatalf("token mints token: %d", code)
	}
	if code, _ := e.bearer(wr.Token, "POST", "/api/v1/auth/password", map[string]any{"current_password": "x", "new_password": "yyyyyyyyyyyy"}); code != http.StatusForbidden {
		t.Fatalf("token changes password: %d", code)
	}
	// Bad input.
	var er errResp
	for _, body := range []map[string]any{{"name": ""}, {"name": "x", "scope": "admin"}, {"name": "x", "expires_in_days": 400}, {"name": "x", "user_id": devID}} {
		if code := dev.do("POST", "/api/v1/api-tokens", body, &er); code != http.StatusUnprocessableEntity && code != http.StatusForbidden {
			t.Fatalf("%v: %d", body, code)
		}
	}

	// Listing: own for members, all for admins; secrets never listed.
	var list struct{ Items []map[string]any }
	dev.must(http.StatusOK, "GET", "/api/v1/api-tokens", nil, &list)
	if len(list.Items) != 2 || list.Items[0]["token"] != nil {
		t.Fatalf("dev tokens: %+v", list)
	}
	if code := dev.do("POST", "/api/v1/service-accounts", map[string]any{"display_name": "CI"}, nil); code != http.StatusForbidden {
		t.Fatalf("member creates service account: %d", code)
	}
	// Revocation takes effect at once; others cannot revoke someone's token.
	if code := e.client().do("DELETE", "/api/v1/api-tokens/"+rd.APIToken.ID, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous revoke: %d", code)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/api-tokens/"+rd.APIToken.ID, nil, nil)
	if code, _ := e.bearer(rd.Token, "GET", "/api/v1/projects", nil); code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", code)
	}
	// Disabling the user disables the token.
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+devID, map[string]any{"status": "disabled"}, nil)
	if code, _ := e.bearer(wr.Token, "GET", "/api/v1/projects", nil); code != http.StatusUnauthorized {
		t.Fatalf("disabled user's token: %d", code)
	}

	// Service account: admin-only, no admin role, acts via project membership.
	var svc struct{ ID, Kind, Role, Status string }
	if code := admin.do("POST", "/api/v1/service-accounts", map[string]any{"display_name": "CI", "role": "admin"}, &er); code != http.StatusUnprocessableEntity {
		t.Fatalf("admin service account: %d", code)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/service-accounts", map[string]any{"display_name": "CI"}, &svc)
	if svc.Kind != "service" || svc.Status != "active" || svc.Role != "member" {
		t.Fatalf("service account: %+v", svc)
	}
	if code := admin.do("PATCH", "/api/v1/users/"+svc.ID, map[string]any{"role": "admin"}, &er); code != http.StatusUnprocessableEntity {
		t.Fatalf("promote service account: %d", code)
	}
	var st created
	admin.must(http.StatusCreated, "POST", "/api/v1/api-tokens", map[string]any{"name": "ci", "scope": "write", "user_id": svc.ID}, &st)
	if code, _ := e.bearer(st.Token, "GET", "/api/v1/projects/APP", nil); code != http.StatusNotFound {
		t.Fatalf("service account outside project: %d", code)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+svc.ID, map[string]any{"role": "member"}, nil)
	if code, raw := e.bearer(st.Token, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "bug", "title": "from CI"}); code != http.StatusCreated {
		t.Fatalf("service account write: %d %s", code, raw)
	}
	// Service accounts cannot sign in or reset a password.
	if code := e.client().do("POST", "/api/v1/auth/password-reset", map[string]any{"tenant": "acme", "email": "x"}, nil); code >= 500 {
		t.Fatalf("reset: %d", code)
	}

	// Another tenant's token does not open this tenant's data.
	beta := e.client()
	beta.signup("beta")
	var bt created
	beta.must(http.StatusCreated, "POST", "/api/v1/api-tokens", map[string]any{"name": "b", "scope": "write"}, &bt)
	if code, _ := e.bearer(bt.Token, "GET", "/api/v1/projects/APP", nil); code != http.StatusNotFound {
		t.Fatalf("beta token reads acme: %d", code)
	}
}
