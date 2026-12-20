package httpapi

import (
	"net/http"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/perm"
	"github.com/krmylmz/hybrid-pm/internal/project"
)

// ---- custom roles (ADR 0046) ----

// need wraps a handler so it answers 403 unless the caller's role grants k
// (screens and money tabs: hiding them in the web client is not enough).
func need(k perm.Key, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := PrincipalFrom(r.Context())
		if !p.Can(k) {
			writeError(w, http.StatusForbidden, "forbidden", "your role does not allow this ("+k+")")
			return
		}
		fn(w, r)
	}
}

func (a *api) permissionCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": perm.Catalog})
}

func (a *api) listRoles(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	roles, err := a.auth.ListRoles(r.Context(), p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": roles})
}

func (a *api) createRole(w http.ResponseWriter, r *http.Request) {
	var in auth.RoleInput
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	role, err := a.auth.CreateRole(r.Context(), p, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, role)
}

func (a *api) updateRole(w http.ResponseWriter, r *http.Request) {
	var in auth.RolePatch
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	role, err := a.auth.UpdateRole(r.Context(), p, r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, role)
}

func (a *api) deleteRole(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	if err := a.auth.DeleteRole(r.Context(), p, r.PathValue("key"), r.URL.Query().Get("move_to")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- user administration: passwords, project blocks (ADR 0047) ----

func (a *api) setUserPassword(w http.ResponseWriter, r *http.Request) {
	var in auth.SetPasswordInput
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	u, err := a.auth.SetUserPassword(r.Context(), p, r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *api) listProjectBlocks(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListProjectBlocks(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) blockProjectUser(w http.ResponseWriter, r *http.Request) {
	var in project.BlockInput
	if !decode(w, r, &in) {
		return
	}
	b, err := a.projects.BlockUser(r.Context(), actor(r), r.PathValue("key"), r.PathValue("user_id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *api) unblockProjectUser(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.UnblockUser(r.Context(), actor(r), r.PathValue("key"), r.PathValue("user_id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- hakediş templates (ADR 0048) ----

func (a *api) listBillingTemplates(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListBillingTemplates(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createBillingTemplate(w http.ResponseWriter, r *http.Request) {
	var in project.BillingTemplateInput
	if !decode(w, r, &in) {
		return
	}
	t, err := a.projects.CreateBillingTemplate(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (a *api) updateBillingTemplate(w http.ResponseWriter, r *http.Request) {
	var in project.BillingTemplateInput
	if !decode(w, r, &in) {
		return
	}
	t, err := a.projects.UpdateBillingTemplate(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *api) deleteBillingTemplate(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteBillingTemplate(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) applyBillingTemplate(w http.ResponseWriter, r *http.Request) {
	var in project.ApplyTemplate
	if !decode(w, r, &in) {
		return
	}
	now := time.Now().UTC()
	items, err := a.projects.ApplyBillingTemplate(r.Context(), actor(r), r.PathValue("key"), r.PathValue("id"), in,
		time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"items": items})
}
