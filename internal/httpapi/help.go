package httpapi

import (
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Raise your hand (ADR 0039): help requests on work items and the pool.

func (a *api) listHelpRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := a.projects.ListHelpRequests(r.Context(), actor(r), project.HelpQuery{
		Status: q.Get("status"), Project: q.Get("project"), Since: q.Get("since"), Item: q.Get("item"), Mine: q.Get("mine") == "true"})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) helpRequestCount(w http.ResponseWriter, r *http.Request) {
	n, err := a.projects.HelpPoolCount(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"active": n})
}

func (a *api) raiseHand(w http.ResponseWriter, r *http.Request) {
	var in project.HelpRequestInput
	if !decode(w, r, &in) {
		return
	}
	h, err := a.projects.RaiseHand(r.Context(), actor(r), r.PathValue("ref"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, h)
}

func (a *api) takeHelpRequest(w http.ResponseWriter, r *http.Request) {
	h, err := a.projects.TakeHelpRequest(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (a *api) closeHelpRequest(resolved bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in project.HelpClose
		if !decode(w, r, &in) {
			return
		}
		h, err := a.projects.CloseHelpRequest(r.Context(), actor(r), r.PathValue("id"), resolved, in)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, h)
	}
}

// Comments on help requests (ADR 0049).

func (a *api) listHelpComments(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListHelpComments(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) addHelpComment(w http.ResponseWriter, r *http.Request) {
	var in project.CommentInput
	if !decode(w, r, &in) {
		return
	}
	c, err := a.projects.AddHelpComment(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (a *api) updateHelpComment(w http.ResponseWriter, r *http.Request) {
	var in project.CommentInput
	if !decode(w, r, &in) {
		return
	}
	c, err := a.projects.UpdateHelpComment(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *api) deleteHelpComment(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteHelpComment(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Project status report (FR-802): one row per visible project.
func (a *api) projectStatusReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := a.projects.ProjectStatusReportOf(r.Context(), actor(r), q.Get("portfolio"), q.Get("today"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
