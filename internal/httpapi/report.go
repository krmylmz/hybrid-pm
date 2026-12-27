package httpapi

import (
	"net/http"
	"strings"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/export"
	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Project dashboard (FR-801, ADR 0026).
func (a *api) projectDashboard(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ProjectDashboardOf(r.Context(), actor(r), r.PathValue("key"), r.URL.Query().Get("today"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Percent complete over time (ADR 0041).
func (a *api) progressHistory(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ProjectProgressHistory(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

var activityLabel = map[string]string{"analysis": "Analiz", "development": "Geliştirme", "test": "Test", "meeting": "Toplantı", "support": "Destek", "other": "Diğer"}

var dimHeader = map[string]string{"person": "Kişi", "project": "Proje", "item": "İş", "activity": "Etkinlik", "week": "Hafta", "month": "Ay"}

// sendTable writes a table as a file download (FR-807).
func (a *api) sendTable(w http.ResponseWriter, r *http.Request, format, name string, t export.Table) {
	ctype, ok := export.Formats[format]
	if !ok {
		a.fail(w, r, apperr.Invalid("format", "must be csv or xlsx"))
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.`+format+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if err := export.Write(w, format, t); err != nil {
		a.log.Error("export", "err", err)
	}
}

// Effort report (FR-804); ?format=csv|xlsx downloads it (FR-807).
func (a *api) effortReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	in := project.EffortQuery{From: q.Get("from"), To: q.Get("to"), Project: q.Get("project"), Status: q.Get("status")}
	if v := q.Get("by"); v != "" {
		in.By = strings.Split(v, ",")
	}
	out, err := a.projects.EffortReportOf(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	format := q.Get("format")
	if format == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	l := wordsFor(r)
	t := export.Table{Sheet: l.t("Efor") + " " + out.From + " " + out.To}
	for _, d := range out.By {
		t.Header = append(t.Header, l.t(dimHeader[d]))
	}
	t.Header = append(t.Header, l.row("Saat", "Faturalanır saat", "Onaylı saat", "Kayıt")...)
	for _, row := range out.Rows {
		cells := make([]any, 0, len(t.Header))
		for i, v := range row.Labels {
			if out.By[i] == "activity" && activityLabel[v] != "" {
				v = l.t(activityLabel[v])
			}
			cells = append(cells, v)
		}
		t.Rows = append(t.Rows, append(cells, row.Hours, row.Billable, row.Approved, row.Entries))
	}
	a.sendTable(w, r, format, l.t("efor")+"-"+out.From+"-"+out.To, t)
}

// Work item list download (FR-807).
func (a *api) exportWorkItems(w http.ResponseWriter, r *http.Request) {
	key := strings.ToUpper(r.PathValue("key"))
	items, err := a.projects.ListWorkItems(r.Context(), actor(r), key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	names, err := a.projects.StatusNames(r.Context(), actor(r), key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	l := wordsFor(r)
	t := export.Table{Sheet: key, Header: l.row("Anahtar", "WBS", "Tür", "Başlık", "Durum", "Öncelik", "Sorumlu",
		"Başlangıç", "Bitiş", "Son tarih", "Süre (iş günü)", "Tahmin (sa)", "Kalan (sa)", "Story point", "Tamamlanma %", "Açıklama")}
	for _, it := range items {
		var dur, pct any
		if it.DurationDays != nil {
			dur = *it.DurationDays
		}
		if it.PercentComplete != nil {
			pct = *it.PercentComplete
		}
		t.Rows = append(t.Rows, []any{it.Key, it.WBS, l.t(itemTypeLabel[it.Type]), it.Title, l.column(names.Of(it.Status)), it.Priority, it.Assignee,
			it.StartDate, it.FinishDate, it.Deadline, dur, it.EstimateHours, it.RemainingHours, it.StoryPoints, pct, it.Description})
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "xlsx"
	}
	a.sendTable(w, r, format, key+"-"+l.t("is-listesi"), t)
}
