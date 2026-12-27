package httpapi

import (
	"net/http"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Approval rules, budget change requests and the month close of one project
// (ADR 0055).

// answer writes out, or the error.
func (a *api) answer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// done answers 204, or the error.
func (a *api) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) approvalDefaults(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ApprovalDefaults(r.Context(), actor(r))
	a.answer(w, r, out, err)
}

func (a *api) setApprovalDefaults(w http.ResponseWriter, r *http.Request) {
	var in project.ApprovalRulesPatch
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetApprovalDefaults(r.Context(), actor(r), in)
	a.answer(w, r, out, err)
}

func (a *api) projectApprovalRules(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ProjectApprovalRules(r.Context(), actor(r), r.PathValue("key"))
	a.answer(w, r, out, err)
}

func (a *api) setProjectApprovalRules(w http.ResponseWriter, r *http.Request) {
	var in project.ApprovalRulesPatch
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetProjectApprovalRules(r.Context(), actor(r), r.PathValue("key"), in)
	a.answer(w, r, out, err)
}

func (a *api) projectBudgetChanges(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ProjectBudgetChanges(r.Context(), actor(r), r.PathValue("key"))
	a.answer(w, r, map[string]any{"items": items}, err)
}

func (a *api) pendingBudgetChanges(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.PendingBudgetChanges(r.Context(), actor(r))
	a.answer(w, r, map[string]any{"items": items}, err)
}

func (a *api) decideBudgetChange(w http.ResponseWriter, r *http.Request) {
	var in project.BudgetDecision
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.DecideBudgetChange(r.Context(), actor(r), r.PathValue("id"), in)
	a.answer(w, r, out, err)
}

func (a *api) withdrawBudgetChange(w http.ResponseWriter, r *http.Request) {
	a.done(w, r, a.projects.WithdrawBudgetChange(r.Context(), actor(r), r.PathValue("id")))
}

func (a *api) pendingBillings(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.PendingBillings(r.Context(), actor(r), time.Now())
	a.answer(w, r, map[string]any{"items": items}, err)
}

func (a *api) listProjectPeriods(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	year, err := yearParam(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if year == 0 {
		year = now.Year()
	}
	out, err := a.projects.ProjectPeriodsOf(r.Context(), actor(r), r.PathValue("key"), year, now)
	a.answer(w, r, out, err)
}

func (a *api) closeProjectPeriod(w http.ResponseWriter, r *http.Request) {
	var in project.PeriodClose
	if !decode(w, r, &in) {
		return
	}
	a.done(w, r, a.projects.CloseProjectPeriod(r.Context(), actor(r), r.PathValue("key"), r.PathValue("month"), in, time.Now().UTC()))
}

func (a *api) reopenProjectPeriod(w http.ResponseWriter, r *http.Request) {
	var in project.PeriodReopen
	if !decode(w, r, &in) {
		return
	}
	a.done(w, r, a.projects.ReopenProjectPeriod(r.Context(), actor(r), r.PathValue("key"), r.PathValue("month"), in))
}
