package project

import "testing"

func TestCheckDocuments(t *testing.T) {
	d := func(s string) *string { return &s }
	pass := TravelDocument{Kind: "passport", Area: "TR", ValidUntil: d("2030-01-01")}
	tr := func(docs ...TravelDocument) TravelDocuments {
		return TravelDocuments{Citizenships: []string{"TR"}, Documents: docs}
	}
	visa := TravelDocument{Kind: "visa", Area: "SCHENGEN", ValidFrom: d("2027-01-01"), ValidUntil: d("2027-03-05")}
	lic := func(until *string, classes ...string) TravelDocument {
		return TravelDocument{Kind: "licence", Area: "TR", ValidUntil: until, Classes: classes}
	}
	for _, c := range []struct {
		name         string
		docs         TravelDocuments
		country      string
		visa, drives bool
		want         string
	}{
		{"home needs nothing", tr(), "TR", false, false, "not_needed"},
		{"nothing entered", TravelDocuments{}, "KR", false, false, "missing"},
		{"no passport", tr(), "KR", false, false, "missing"},
		{"passport", tr(pass), "KR", false, false, "ok"},
		{"passport ends during the trip", tr(TravelDocument{Kind: "passport", ValidUntil: d("2027-03-04")}), "KR", false, false, "missing"},
		{"passport ends within six months", tr(TravelDocument{Kind: "passport", ValidUntil: d("2027-09-04")}), "KR", false, false, "expiring"},
		{"passport of exactly six months", tr(TravelDocument{Kind: "passport", ValidUntil: d("2027-09-05")}), "KR", false, false, "ok"},
		{"the better of two passports", tr(TravelDocument{Kind: "passport", ValidUntil: d("2027-06-01")}, pass), "KR", false, false, "ok"},
		{"visa missing", tr(pass), "DE", true, false, "missing"},
		{"schengen visa to its last day", tr(pass, visa), "DE", true, false, "ok"},
		{"schengen visa elsewhere", tr(pass, visa), "KR", true, false, "missing"},
		{"visa starts too late", tr(pass, TravelDocument{Kind: "visa", Area: "DE", ValidFrom: d("2027-03-02"), ValidUntil: d("2027-12-01")}), "DE", true, false, "missing"},
		{"residence permit", tr(pass, TravelDocument{Kind: "residence", Area: "DE", ValidUntil: d("2028-01-01")}), "DE", true, false, "ok"},
		{"schengen citizen inside schengen", TravelDocuments{Citizenships: []string{"DE"}}, "FR", false, false, "not_needed"},
		{"schengen citizen outside", TravelDocuments{Citizenships: []string{"DE"}}, "TR", false, false, "missing"},
		{"drives without a licence", tr(), "TR", false, true, "missing"},
		{"drives", tr(lic(nil, "A2", "B")), "TR", false, true, "ok"},
		{"motorcycle only", tr(lic(nil, "A2")), "TR", false, true, "missing"},
		{"licence expired", tr(lic(d("2027-03-01"), "B")), "TR", false, true, "missing"},
	} {
		if got := checkDocuments(c.docs, c.country, "2027-03-01", "2027-03-05", c.visa, c.drives); got.Status != c.want {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
}
