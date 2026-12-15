package httpapi

import (
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// bulkEditWorkItems applies one patch, or delete, to many items (FR-310).
func (a *api) bulkEditWorkItems(w http.ResponseWriter, r *http.Request) {
	var in project.BulkEdit
	if !decode(w, r, &in) {
		return
	}
	res, err := a.projects.BulkEditWorkItems(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
