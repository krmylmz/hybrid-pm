package httpapi

import (
	"net/http"
	"strconv"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Working calendars and leave (FR-404, ADR 0024).

func yearParam(r *http.Request) (int, error) {
	v := r.URL.Query().Get("year")
	if v == "" {
		return 0, nil
	}
	y, err := strconv.Atoi(v)
	if err != nil {
		return 0, apperr.Invalid("year", "must be a year such as 2027")
	}
	return y, nil
}

func (a *api) listCalendars(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ListCalendars(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *api) getCalendar(w http.ResponseWriter, r *http.Request) {
	year, err := yearParam(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out, err := a.projects.GetCalendar(r.Context(), actor(r), r.PathValue("id"), year)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createCalendar(w http.ResponseWriter, r *http.Request) {
	var in project.CalendarInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.CreateCalendar(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *api) updateCalendar(w http.ResponseWriter, r *http.Request) {
	var in project.CalendarPatch
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.UpdateCalendar(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) deleteCalendar(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteCalendar(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) setCalendarDay(w http.ResponseWriter, r *http.Request) {
	var in project.CalendarException
	if !decode(w, r, &in) {
		return
	}
	in.Day = r.PathValue("day")
	out, err := a.projects.SetCalendarDay(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) deleteCalendarDay(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteCalendarDay(r.Context(), actor(r), r.PathValue("id"), r.PathValue("day")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) addHolidays(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Year int `json:"year"`
	}
	if !decode(w, r, &in) {
		return
	}
	n, err := a.projects.AddHolidays(r.Context(), actor(r), r.PathValue("id"), in.Year)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": n})
}

func (a *api) listLeaves(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := a.projects.ListLeaves(r.Context(), actor(r), q.Get("resource"), q.Get("from"), q.Get("to"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *api) createLeave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		project.LeaveInput
		Resource string `json:"resource"` // "me" (default) or a resource id
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Resource == "" {
		in.Resource = "me"
	}
	out, err := a.projects.CreateLeave(r.Context(), actor(r), in.Resource, in.LeaveInput)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *api) deleteLeave(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteLeave(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Capacity and resource load heatmap (FR-701, FR-702, ADR 0025).
func (a *api) capacity(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	weeks := 0
	if v := q.Get("weeks"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			a.fail(w, r, apperr.Invalid("weeks", "must be a number"))
			return
		}
		weeks = n
	}
	out, err := a.projects.Capacity(r.Context(), actor(r), q.Get("from"), weeks)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Team calendar (ADR 0051): who works on which project, is off or is free.
func (a *api) teamCalendar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := a.projects.TeamCalendar(r.Context(), actor(r), q.Get("from"), q.Get("to"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
