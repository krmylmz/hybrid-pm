package httpapi

import (
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/auth"
)

// API tokens and service accounts (FR-1002, ADR 0030).

func (a *api) listTokens(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	items, err := a.auth.ListTokens(r.Context(), p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// createToken returns the secret once, in "token"; it is never shown again.
func (a *api) createToken(w http.ResponseWriter, r *http.Request) {
	var in auth.TokenInput
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	t, secret, err := a.auth.CreateToken(r.Context(), p, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"token": secret, "api_token": t})
}

func (a *api) revokeToken(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	if err := a.auth.RevokeToken(r.Context(), p, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) createServiceAccount(w http.ResponseWriter, r *http.Request) {
	var in auth.ServiceAccountInput
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	u, err := a.auth.CreateServiceAccount(r.Context(), p, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}
