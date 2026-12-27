package httpapi

import (
	"net/http"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Month-end close of time entry and time rules (FR-506, ADR 0043).

func (a *api) listTimePeriods(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	year, err := yearParam(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if year == 0 {
		year = now.Year()
	}
	out, err := a.projects.TimePeriodsOf(r.Context(), actor(r), year, now)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) closeTimePeriod(w http.ResponseWriter, r *http.Request) {
	var in project.PeriodClose
	if !decode(w, r, &in) {
		return
	}
	if err := a.projects.ClosePeriod(r.Context(), actor(r), r.PathValue("month"), in, time.Now().UTC()); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) reopenTimePeriod(w http.ResponseWriter, r *http.Request) {
	var in project.PeriodReopen
	if !decode(w, r, &in) {
		return
	}
	if err := a.projects.ReopenPeriod(r.Context(), actor(r), r.PathValue("month"), in); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) getTimePolicy(w http.ResponseWriter, r *http.Request) {
	p, err := a.projects.TimePolicyOf(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *api) updateTimePolicy(w http.ResponseWriter, r *http.Request) {
	var in project.TimePolicyPatch
	if !decode(w, r, &in) {
		return
	}
	p, err := a.projects.UpdateTimePolicy(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
