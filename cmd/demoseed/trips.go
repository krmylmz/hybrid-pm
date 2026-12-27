package main

import "time"

// Business trips (ADR 0052): a travel budget per heading, a day budget and
// trips in every state for the ERP (TRY), data centre move and LOJ (EUR)
// projects. Days are relative to this Monday, so some trips are over, one
// is under way and others are still being planned.

type tripPlan struct {
	project, item       string // item = work item name ("" = whole project)
	purpose, city, land string
	note                string
	who                 []tripPerson
}

type tripPerson struct {
	key      string
	from, to int    // days from this Monday
	state    string // draft, pending, accepted, active, done, declined
	reason   string // why declined
	visa     bool
	costs    []tripCost
	// actual costs, on the first day of the trip
	spent []tripCost
}

type tripCost struct {
	kind     string
	quantity float64
	amount   float64
	currency string
}

var travelBudgets = []struct {
	project string
	days    int
	lines   []tripCost // amount = the whole line
}{
	{"ERP", 60, []tripCost{{"ticket", 0, 90000, "TRY"}, {"accommodation", 0, 140000, "TRY"}, {"per_diem", 0, 60000, "TRY"}, {"vehicle", 0, 25000, "TRY"}, {"other", 0, 150000, "TRY"}}},
	{"DCM", 30, []tripCost{{"ticket", 0, 60000, "TRY"}, {"accommodation", 0, 45000, "TRY"}, {"per_diem", 0, 18000, "TRY"}, {"other", 0, 75000, "TRY"}}},
	{"LOJ", 45, []tripCost{{"ticket", 0, 4200, "EUR"}, {"accommodation", 0, 5400, "EUR"}, {"per_diem", 0, 2600, "EUR"},
		{"vehicle", 0, 1500, "EUR"}, {"visa", 0, 360, "EUR"}, {"other", 0, 4000, "EUR"}}},
}

func tripPlans() []tripPlan {
	izmir := []tripCost{{"ticket", 1, 4800, "TRY"}, {"accommodation", 3, 5200, "TRY"}, {"per_diem", 4, 1500, "TRY"}}
	izmirSpent := []tripCost{{"ticket", 0, 5150, "TRY"}, {"accommodation", 0, 14700, "TRY"}, {"per_diem", 0, 6000, "TRY"}}
	manisa := []tripCost{{"ticket", 1, 5200, "TRY"}, {"accommodation", 4, 5400, "TRY"}, {"per_diem", 5, 1500, "TRY"}, {"vehicle", 5, 2400, "TRY"}}
	duisburg := []tripCost{{"ticket", 1, 390, "EUR"}, {"accommodation", 4, 118, "EUR"}, {"per_diem", 5, 45, "EUR"}, {"vehicle", 5, 52, "EUR"}, {"visa", 1, 90, "EUR"}}
	week := []tripCost{{"ticket", 1, 390, "EUR"}, {"accommodation", 6, 118, "EUR"}, {"per_diem", 7, 45, "EUR"}, {"vehicle", 7, 52, "EUR"}}
	return []tripPlan{
		{project: "ERP", purpose: "Lojistik süreç atölyesi", city: "İzmir", land: "TR", who: []tripPerson{
			{key: "gizem", from: -33, to: -30, state: "done", costs: izmir, spent: izmirSpent},
			{key: "mehmet", from: -33, to: -30, state: "done", costs: izmir, spent: izmirSpent},
		}},
		{project: "ERP", purpose: "Fabrikada üretim testleri", city: "Manisa", land: "TR", note: "Fabrika girişi için kimlik fotokopisi bir hafta önce gönderilmeli.", who: []tripPerson{
			{key: "zeynep", from: 14, to: 18, state: "active", costs: manisa},
			{key: "gizem", from: 14, to: 18, state: "accepted", costs: manisa[:3]},
			{key: "fatma", from: 14, to: 18, state: "pending", costs: manisa[:3]},
		}},
		{project: "ERP", purpose: "Banka entegrasyonu çalışması", city: "İstanbul", land: "TR", who: []tripPerson{
			{key: "kim", from: 20, to: 25, state: "pending", costs: []tripCost{{"ticket", 1, 1150, "USD"}, {"accommodation", 5, 6200, "TRY"}, {"per_diem", 6, 1500, "TRY"}}},
		}},
		{project: "DCM", purpose: "Yeni veri merkezinde saha çalışması", city: "İstanbul", land: "TR", who: []tripPerson{
			{key: "kerem", from: -19, to: -15, state: "done", costs: []tripCost{{"ticket", 1, 4200, "TRY"}, {"accommodation", 4, 5600, "TRY"}, {"per_diem", 5, 1500, "TRY"}},
				spent: []tripCost{{"ticket", 0, 4350, "TRY"}, {"accommodation", 0, 23800, "TRY"}, {"per_diem", 0, 7500, "TRY"}}},
			{key: "can", from: 15, to: 18, state: "accepted", costs: []tripCost{{"ticket", 1, 4400, "TRY"}, {"accommodation", 4, 6300, "TRY"}, {"per_diem", 4, 1500, "TRY"}}},
		}},
		{project: "LOJ", item: "Saha kurulumu (400 araç)", purpose: "1. parti araç kurulumu", city: "Duisburg", land: "DE", who: []tripPerson{
			{key: "can", from: -28, to: -24, state: "done", costs: duisburg, spent: []tripCost{{"ticket", 0, 412, "EUR"}, {"accommodation", 0, 496, "EUR"}, {"per_diem", 0, 225, "EUR"}, {"vehicle", 0, 268, "EUR"}, {"visa", 0, 90, "EUR"}}},
			{key: "kerem", from: -28, to: -24, state: "done", costs: duisburg, spent: []tripCost{{"ticket", 0, 398, "EUR"}, {"accommodation", 0, 480, "EUR"}, {"per_diem", 0, 225, "EUR"}, {"visa", 0, 90, "EUR"}, {"other", 0, 65, "EUR"}}},
		}},
		{project: "LOJ", item: "Saha kurulumu (400 araç)", purpose: "2. parti araç kurulumu", city: "Duisburg", land: "DE", note: "Depo hafta içi 07:00–16:00 açık; güvenlik ayakkabısı zorunlu.", who: []tripPerson{
			{key: "can", from: 0, to: 6, state: "active", visa: true, costs: week, spent: []tripCost{{"ticket", 0, 405, "EUR"}}},
			{key: "oguz", from: 21, to: 25, state: "pending", visa: true, costs: duisburg},
			{key: "kerem", from: 9, to: 13, state: "declined", visa: true, reason: "Bu tarihlerde yıllık iznim var; bir hafta sonrası uygun.", costs: duisburg},
		}},
	}
}

// travelDocuments (ADR 0053): every traveller enters their own, so the trips
// show each verdict: fine, passport expiring, visa missing.
func (s *seeder) travelDocuments() {
	in := func(months int) string { return ds(s.today.AddDate(0, months, 0)) }
	passport := func(country string, months int) map[string]any {
		return map[string]any{"kind": "passport", "area": country, "valid_until": in(months)}
	}
	schengen := func(months int) map[string]any {
		return map[string]any{"kind": "visa", "area": "SCHENGEN", "visa_type": "C (iş)", "entries": "multiple", "valid_from": in(-3), "valid_until": in(months)}
	}
	licence := func(country string, international bool, classes ...string) map[string]any {
		return map[string]any{"kind": "licence", "area": country, "valid_until": in(60), "classes": classes, "international": international}
	}
	for key, d := range map[string][]map[string]any{
		"can":    {passport("TR", 50), schengen(9), licence("TR", true, "B")},
		"kerem":  {passport("TR", 4), schengen(3), licence("TR", false, "B", "C")},
		"oguz":   {passport("TR", 30), licence("TR", false, "B")},
		"zeynep": {licence("TR", false, "B")},
		"gizem":  {passport("TR", 80), licence("TR", false, "B")},
		"kim":    {passport("KR", 70)},
	} {
		home := "TR"
		if key == "kim" {
			home = "KR"
		}
		s.must(s.as(key), "PUT", "/my-travel-documents", map[string]any{"citizenships": []string{home}, "documents": d}, nil)
	}
}

func (s *seeder) businessTrips() {
	s.step("business trips, travel budgets and documents")
	s.travelDocuments()
	labels := map[string]string{"ticket": "Uçak ve tren biletleri", "accommodation": "Konaklama", "per_diem": "Harcırah", "vehicle": "Araç kiralama",
		"visa": "Vize başvuru ücretleri", "other": "Diğer seyahat giderleri"}
	for _, b := range travelBudgets {
		pm := s.as(s.projects[b.project].spec.pm)
		s.must(pm, "PUT", "/projects/"+b.project+"/travel/settings", map[string]any{"days": b.days}, nil)
		for _, l := range b.lines {
			s.must(pm, "POST", "/projects/"+b.project+"/budget-lines", map[string]any{"category": "expense", "travel_kind": l.kind,
				"label": labels[l.kind], "amount": l.amount, "currency": l.currency}, nil)
		}
	}
	m := monday(s.today)
	day := func(n int) time.Time { return m.AddDate(0, 0, n) }
	for _, r := range []struct {
		country  string
		amount   float64
		currency string
	}{{"TR", 1500, "TRY"}, {"DE", 45, "EUR"}, {"NL", 47, "EUR"}, {"FR", 47, "EUR"}, {"KR", 60, "USD"}} {
		s.must(s.as("ahmet"), "PUT", "/per-diem-rates/"+r.country, map[string]any{"amount": r.amount, "currency": r.currency}, nil)
	}
	for _, tp := range tripPlans() {
		p := s.projects[tp.project]
		pm := s.as(p.spec.pm)
		body := map[string]any{"purpose": tp.purpose, "city": tp.city, "country": tp.land}
		if tp.note != "" {
			body["note"] = tp.note
		}
		if tp.item != "" {
			it := p.byName[tp.item]
			if it == nil {
				fatal("trip: %s/%s not found", tp.project, tp.item)
			}
			body["work_item"] = it.Key
		}
		var who []map[string]any
		for _, w := range tp.who {
			var costs []map[string]any
			for _, c := range w.costs {
				costs = append(costs, map[string]any{"kind": c.kind, "quantity": c.quantity, "unit_amount": c.amount, "currency": c.currency, "from_table": c.kind == "per_diem"})
			}
			who = append(who, map[string]any{"user_id": s.users[w.key].id, "start_date": ds(day(w.from)), "end_date": ds(day(w.to)), "costs": costs, "visa_required": w.visa})
		}
		body["travellers"] = who
		var trip struct {
			Travellers []struct {
				ID     string `json:"id"`
				UserID string `json:"user_id"`
			} `json:"travellers"`
		}
		s.must(pm, "POST", "/projects/"+tp.project+"/trips", body, &trip)
		ids := map[string]string{}
		for _, v := range trip.Travellers {
			ids[v.UserID] = v.ID
		}
		for _, w := range tp.who {
			path := "/trip-travellers/" + ids[s.users[w.key].id]
			if w.state == "draft" {
				continue
			}
			s.must(pm, "POST", path+"/send", map[string]any{}, nil)
			if w.state == "pending" {
				continue
			}
			if w.state == "declined" {
				s.must(s.as(w.key), "POST", path+"/decline", map[string]any{"reason": w.reason}, nil)
				continue
			}
			s.must(s.as(w.key), "POST", path+"/accept", map[string]any{}, nil)
			if w.state == "accepted" {
				continue
			}
			s.must(pm, "POST", path+"/activate", map[string]any{}, nil)
			for _, c := range w.spent {
				s.must(pm, "POST", path+"/expenses", map[string]any{"date": ds(day(w.from)), "kind": c.kind, "description": labels[c.kind],
					"amount": c.amount, "currency": c.currency}, nil)
			}
			if w.state == "done" {
				s.must(pm, "POST", path+"/complete", map[string]any{}, nil)
			}
		}
	}
}
