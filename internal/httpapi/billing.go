package httpapi

import (
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Progress billing / hakediş (ADR 0045): contract, billing plan with
// planned vs actual figures, approval (locks the period), other costs.

func (a *api) projectBilling(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ProjectBillingOf(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) setContract(w http.ResponseWriter, r *http.Request) {
	var in project.ContractInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetContract(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createBilling(w http.ResponseWriter, r *http.Request) {
	var in project.BillingInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.CreateBilling(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *api) updateBilling(w http.ResponseWriter, r *http.Request) {
	var in project.BillingPatch
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.UpdateBilling(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) deleteBilling(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteBilling(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) approveBilling(w http.ResponseWriter, r *http.Request) {
	var in project.BillingApprove
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.ApproveBilling(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createCostEntry(w http.ResponseWriter, r *http.Request) {
	var in project.CostEntryInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.CreateCostEntry(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *api) deleteCostEntry(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteCostEntry(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
