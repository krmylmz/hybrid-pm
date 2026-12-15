package httpapi

import "net/http"

// Project dashboard (FR-801, ADR 0026).
func (a *api) projectDashboard(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ProjectDashboardOf(r.Context(), actor(r), r.PathValue("key"), r.URL.Query().Get("today"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
