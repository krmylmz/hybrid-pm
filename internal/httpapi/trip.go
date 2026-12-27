package httpapi

import (
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/export"
	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Business trips and the travel budget (ADR 0052).

func (a *api) projectTravel(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ProjectTravelOf(r.Context(), actor(r), r.PathValue("key"))
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) setTravelSettings(w http.ResponseWriter, r *http.Request) {
	var in project.TravelSettings
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetTravelSettings(r.Context(), actor(r), r.PathValue("key"), in)
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) createTrip(w http.ResponseWriter, r *http.Request) {
	var in project.TripInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.CreateTrip(r.Context(), actor(r), r.PathValue("key"), in)
	a.reply(w, r, http.StatusCreated, out, err)
}

func (a *api) updateTrip(w http.ResponseWriter, r *http.Request) {
	var in project.TripPatch
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.UpdateTrip(r.Context(), actor(r), r.PathValue("id"), in)
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) deleteTrip(w http.ResponseWriter, r *http.Request) {
	a.replyNone(w, r, a.projects.DeleteTrip(r.Context(), actor(r), r.PathValue("id")))
}

func (a *api) addTraveller(w http.ResponseWriter, r *http.Request) {
	var in project.TravellerInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.AddTraveller(r.Context(), actor(r), r.PathValue("id"), in)
	a.reply(w, r, http.StatusCreated, out, err)
}

func (a *api) updateTraveller(w http.ResponseWriter, r *http.Request) {
	var in project.TravellerPatch
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.UpdateTraveller(r.Context(), actor(r), r.PathValue("id"), in)
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) removeTraveller(w http.ResponseWriter, r *http.Request) {
	a.replyNone(w, r, a.projects.RemoveTraveller(r.Context(), actor(r), r.PathValue("id")))
}

func (a *api) moveTraveller(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{}
		if !decode(w, r, &in) {
			return
		}
		out, err := a.projects.MoveTraveller(r.Context(), actor(r), r.PathValue("id"), step)
		a.reply(w, r, http.StatusOK, out, err)
	}
}

func (a *api) answerTrip(accept bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in project.TripAnswer
		if !decode(w, r, &in) {
			return
		}
		a.replyNone(w, r, a.projects.AnswerTrip(r.Context(), actor(r), r.PathValue("id"), accept, in))
	}
}

func (a *api) addTripExpense(w http.ResponseWriter, r *http.Request) {
	var in project.TripExpenseInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.AddTripExpense(r.Context(), actor(r), r.PathValue("id"), in)
	a.reply(w, r, http.StatusCreated, out, err)
}

func (a *api) myTrips(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.MyTrips(r.Context(), actor(r))
	a.reply(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a *api) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, status, body)
}

func (a *api) replyNone(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var tripStatusLabel = map[string]string{"draft": "Taslak", "pending": "Yanıt bekliyor", "accepted": "Onaylandı", "active": "Aktif",
	"done": "Tamamlandı", "cancelled": "İptal"}

// Travel report; ?format=csv|xlsx downloads the projects, or with
// &view=trips who travels when.
func (a *api) travelReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	view := q.Get("view")
	if view != "" && view != "projects" && view != "trips" {
		a.fail(w, r, apperr.Invalid("view", "must be projects or trips"))
		return
	}
	out, err := a.projects.TravelReportOf(r.Context(), actor(r), q.Get("portfolio"))
	format := q.Get("format")
	if err != nil || format == "" {
		a.reply(w, r, http.StatusOK, out, err)
		return
	}
	l := wordsFor(r)
	if view == "trips" {
		t := export.Table{Sheet: l.t("Seyahatler") + " " + out.AsOf, Header: l.row("Proje", "Kişi", "Amaç", "Şehir", "Ülke", "Gidiş", "Dönüş", "Gün",
			"Durum", "Tahmin", "Gerçekleşen", "Para birimi")}
		for _, x := range out.Trips {
			t.Rows = append(t.Rows, []any{x.ProjectKey, x.Name, x.Purpose, x.City, x.Country, x.StartDate, x.EndDate, x.Days,
				l.t(tripStatusLabel[x.Status]), x.Estimate, x.Actual, x.Currency})
		}
		a.sendTable(w, r, format, l.t("seyahatler")+"-"+out.AsOf, t)
		return
	}
	head := l.row("Proje", "Ad", "Para birimi", "Bütçe", "Gerçekleşen", "Ayrılmış", "Kalan", "Sırada",
		"Gün bütçesi", "Kullanılan gün", "Ayrılmış gün", "Kalan gün")
	for _, h := range l.row("Bütçe", "Gerçekleşen", "Ayrılmış", "Kalan") {
		head = append(head, h+" ("+out.Currency+")")
	}
	t := export.Table{Sheet: l.t("Seyahat bütçesi") + " " + out.AsOf, Header: head}
	for _, p := range out.Projects {
		cells := []any{p.ProjectKey, p.ProjectName, p.Currency, p.Total.Budget, p.Total.Actual, p.Total.Reserved, p.Total.Remaining, p.Total.Queued,
			intOrNil(p.Days.Budget), p.Days.Used, p.Days.Reserved, intOrNil(p.Days.Remaining)}
		if f := p.Reporting; f != nil {
			cells = append(cells, f.Budget, f.Actual, f.Reserved, f.Remaining)
		} else {
			cells = append(cells, nil, nil, nil, nil)
		}
		t.Rows = append(t.Rows, cells)
	}
	a.sendTable(w, r, format, l.t("seyahat-butcesi")+"-"+out.AsOf, t)
}

func intOrNil(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

// sessionOnly refuses API tokens: travel documents are personal data.
func sessionOnly(w http.ResponseWriter, r *http.Request) bool {
	if p, _ := PrincipalFrom(r.Context()); p.TokenID != "" {
		writeError(w, http.StatusForbidden, "forbidden", "not available to API tokens")
		return false
	}
	return true
}

func (a *api) myTravelDocuments(w http.ResponseWriter, r *http.Request) {
	if !sessionOnly(w, r) {
		return
	}
	out, err := a.projects.MyTravelDocuments(r.Context(), actor(r))
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) setMyTravelDocuments(w http.ResponseWriter, r *http.Request) {
	var in project.TravelDocuments
	if !sessionOnly(w, r) || !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetMyTravelDocuments(r.Context(), actor(r), in)
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) userTravelDocuments(w http.ResponseWriter, r *http.Request) {
	if !sessionOnly(w, r) {
		return
	}
	out, err := a.projects.UserTravelDocuments(r.Context(), actor(r), r.PathValue("id"))
	a.reply(w, r, http.StatusOK, out, err)
}

// Per diem table (ADR 0054).

func (a *api) listPerDiemRates(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ListPerDiemRates(r.Context(), actor(r))
	a.reply(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a *api) setPerDiemRate(w http.ResponseWriter, r *http.Request) {
	var in project.PerDiemInput
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetPerDiemRate(r.Context(), actor(r), r.PathValue("country"), in)
	a.reply(w, r, http.StatusOK, out, err)
}

func (a *api) deletePerDiemRate(w http.ResponseWriter, r *http.Request) {
	a.replyNone(w, r, a.projects.DeletePerDiemRate(r.Context(), actor(r), r.PathValue("country")))
}
