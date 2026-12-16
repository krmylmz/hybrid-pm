package httpapi

import (
	"mime"
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Imports and exports of other tools' files (FR-1004, FR-1005).

const importMaxBytes = 20 << 20

func (a *api) importMSProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		XML    string `json:"xml"`
		DryRun bool   `json:"dry_run"`
		project.ImportOptions
	}
	if !decodeMax(w, r, &in, importMaxBytes) {
		return
	}
	res, err := a.projects.ImportMSProject(r.Context(), actor(r), r.PathValue("key"), []byte(in.XML), in.DryRun, in.ImportOptions)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if in.DryRun {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}

func (a *api) importJira(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CSV    string `json:"csv"`
		DryRun bool   `json:"dry_run"`
		project.ImportOptions
	}
	if !decodeMax(w, r, &in, importMaxBytes) {
		return
	}
	res, err := a.projects.ImportJira(r.Context(), actor(r), r.PathValue("key"), []byte(in.CSV), in.DryRun, in.ImportOptions)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if in.DryRun {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}

func (a *api) exportMSProject(w http.ResponseWriter, r *http.Request) {
	name, data, err := a.projects.ExportMSProject(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	_, _ = w.Write(data)
}
