package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// person is one demo user (and, with resRole, their resource).
type person struct {
	key, name, local string
	role             string // system role key (admin, pmo, pm, member, viewer, guest, finans)
	resRole, dept    string // resource role and department; "" = no resource
	theme, locale    string
	calendar         string  // resource calendar: "" = the default, kr = Korea office
	capacity         float64 // daily capacity hours, 0 = 8
	invited          bool    // invited, never signed in
	blocked          string  // blocked (left the company), with this reason
	username         string
}

func (p person) email() string { return p.local + "@demo.local" }

var people = []person{
	{key: "ahmet", name: "Ahmet Yılmaz", local: "ahmet.yilmaz", role: "admin", resRole: "Proje Yöneticisi", dept: "PMO", theme: "light", username: "admin"},
	{key: "elif", name: "Elif Şahin", local: "elif.sahin", role: "pmo", resRole: "Proje Yöneticisi", dept: "PMO", theme: "ocean"},
	{key: "burak", name: "Burak Demir", local: "burak.demir", role: "pm", resRole: "Proje Yöneticisi", dept: "Kurumsal Uygulamalar"},
	{key: "ayse", name: "Ayşe Kaya", local: "ayse.kaya", role: "pm", resRole: "Proje Yöneticisi", dept: "Dijital Ürünler", theme: "forest"},
	{key: "can", name: "Can Öztürk", local: "can.ozturk", role: "pm", resRole: "Proje Yöneticisi", dept: "Altyapı"},
	{key: "selin", name: "Selin Aydın", local: "selin.aydin", role: "pm", resRole: "Proje Yöneticisi", dept: "Dijital Ürünler", theme: "dark"},
	{key: "gizem", name: "Gizem Erdoğan", local: "gizem.erdogan", role: "member", resRole: "ERP Danışmanı", dept: "Kurumsal Uygulamalar"},
	{key: "zeynep", name: "Zeynep Arslan", local: "zeynep.arslan", role: "member", resRole: "İş Analisti", dept: "Analiz", theme: "sunset"},
	{key: "mehmet", name: "Mehmet Çelik", local: "mehmet.celik", role: "member", resRole: "Yazılım Geliştirici", dept: "Yazılım"},
	{key: "emre", name: "Emre Koç", local: "emre.koc", role: "member", resRole: "Yazılım Geliştirici", dept: "Yazılım"},
	{key: "murat", name: "Murat Kurt", local: "murat.kurt", role: "member", resRole: "Yazılım Geliştirici", dept: "Yazılım"},
	{key: "oguz", name: "Oğuz Şen", local: "oguz.sen", role: "member", resRole: "Yazılım Geliştirici", dept: "Yazılım"},
	{key: "kim", name: "Kim Min-jun", local: "kim.minjun", role: "member", resRole: "Yazılım Geliştirici", dept: "Seul Ofisi", locale: "en", calendar: "kr"},
	{key: "fatma", name: "Fatma Yıldız", local: "fatma.yildiz", role: "member", resRole: "Test Uzmanı", dept: "Kalite"},
	{key: "kerem", name: "Kerem Aksoy", local: "kerem.aksoy", role: "member", resRole: "DevOps Mühendisi", dept: "Altyapı", theme: "dark"},
	{key: "deniz", name: "Deniz Polat", local: "deniz.polat", role: "member", resRole: "UI/UX Tasarımcı", dept: "Tasarım", theme: "sunset"},
	{key: "tolga", name: "Tolga Eren", local: "tolga.eren", role: "member", resRole: "Yazılım Geliştirici", dept: "Yazılım", blocked: "İşten ayrıldı (27.11.2026); hesap kapatıldı"},
	{key: "derya", name: "Derya Acar", local: "derya.acar", role: "pm", dept: "Dijital Ürünler"}, // portfolio manager
	{key: "hakan", name: "Hakan Tunç", local: "hakan.tunc", role: "viewer"},
	{key: "serkan", name: "Serkan Uçar", local: "serkan.ucar", role: "finans"},
	{key: "lale", name: "Lale Güneş", local: "lale.gunes", role: "guest"},
	{key: "cem", name: "Cem Arıkan", local: "cem.arikan", role: "member", invited: true},
}

// generic resources (no user): key -> name, role, department, capacity
var genericResources = []struct {
	key, name, role, dept string
	capacity              float64
}{
	{"testpro", "TestPro Dış Test Ekibi", "Test Uzmanı", "Dış kaynak", 16},
	{"saha", "Saha Teknisyeni (taşeron)", "Saha Teknisyeni", "Dış kaynak", 9},
}

// role rate cards (TRY per hour): cost and bill, before and after the July raise.
var roleRates = []struct {
	role                       string
	cost1, bill1, cost2, bill2 float64
}{
	{"Proje Yöneticisi", 1300, 2100, 1500, 2400},
	{"ERP Danışmanı", 1250, 2200, 1450, 2500},
	{"İş Analisti", 950, 1600, 1100, 1800},
	{"Yazılım Geliştirici", 900, 1500, 1050, 1700},
	{"Test Uzmanı", 700, 1200, 800, 1350},
	{"DevOps Mühendisi", 1050, 1700, 1200, 1950},
	{"UI/UX Tasarımcı", 800, 1350, 920, 1500},
	{"Saha Teknisyeni", 550, 900, 650, 1000},
}

func (s *seeder) run() {
	s.resources = map[string]string{}
	s.calendars = map[string]string{}
	s.holidays = map[string]map[string]bool{}
	s.leaves = map[string]map[string]bool{}
	s.approvers = map[string]string{}

	s.setupOrg()
	s.setupCalendars()
	s.setupResources()
	s.setupFinance()
	s.setupLeaves()
	s.setupPortfolios()

	s.buildProjects()

	s.logTime()
	s.approveTime()
	s.backfillHistory() // before hakediş approvals freeze their figures
	s.businessTrips()
	s.billingFlow()
	s.approvalFlow()
	s.closePeriods()
	s.collaboration()
	s.finish()
}

// ---------------------------------------------------------------- org + users

func (s *seeder) setupOrg() {
	s.step("organization, roles and users")
	admin := &user{p: people[0]}
	var me struct {
		User   struct{ ID string }
		Tenant struct{ ID string }
	}
	err := s.call(admin, "POST", "/auth/signup", map[string]string{"tenant_slug": s.slug, "tenant_name": "Demo Bilişim A.Ş.",
		"email": admin.p.email(), "password": s.password, "display_name": admin.p.name}, &me)
	if err != nil {
		if ae, ok := err.(*apiError); ok && ae.Status == 409 {
			fatal("organization %q already exists: seed an empty database or pass -tenant <other slug>", s.slug)
		}
		fatal("%v", err)
	}
	admin.id = me.User.ID
	s.tenantID = me.Tenant.ID
	s.users["ahmet"] = admin

	// A custom role besides the six presets (ADR 0046).
	s.must(admin, "POST", "/roles", map[string]any{"key": "finans", "name": "Finans uzmanı",
		"description": "Bütçe, maliyet ve hakediş ekranları, tüm raporlar, kur tablosu ve hakediş onayı.",
		"permissions": []string{"screen.my_work", "screen.portfolio", "screen.calendar", "screen.reports", "tab.budget", "tab.travel", "tab.costs", "tab.billing", "users.view", "data.write",
			"fx.manage", "billing.approve", "billing.templates", "reports.all"}}, nil)

	for _, p := range people[1:] {
		var u struct{ ID string }
		s.must(admin, "POST", "/users", map[string]string{"email": p.email(), "display_name": p.name, "role": p.role}, &u)
		s.users[p.key] = &user{p: p, id: u.ID}
		if p.invited {
			continue
		}
		body := map[string]any{"password": s.password, "must_change": false}
		if p.username != "" {
			body["username"] = p.username
		}
		s.must(admin, "POST", "/users/"+u.ID+"/password", body, nil)
	}
	if people[0].username != "" {
		s.must(admin, "POST", "/users/"+admin.id+"/password", map[string]any{"password": s.password, "must_change": false, "username": people[0].username}, nil)
		admin.cookie = ""
	}
	for _, p := range people {
		if p.invited {
			continue
		}
		patch := map[string]any{}
		if p.theme != "" {
			patch["theme"] = p.theme
		}
		if p.locale != "" {
			patch["locale"] = p.locale
		}
		if len(patch) > 0 {
			s.must(s.as(p.key), "PATCH", "/auth/me", patch, nil)
		}
	}
}

// ---------------------------------------------------------------- calendars

func (s *seeder) setupCalendars() {
	s.step("working calendars and holidays")
	admin := s.as("ahmet")
	var c struct{ ID string }
	s.must(admin, "POST", "/calendars", map[string]any{"name": "Türkiye standart (Pzt–Cum, 8 saat)", "country": "TR", "is_default": true}, &c)
	s.calendars["tr"] = c.ID
	s.must(admin, "POST", "/calendars", map[string]any{"name": "Seul ofisi (Kore)", "country": "KR"}, &c)
	s.calendars["kr"] = c.ID
	s.must(admin, "POST", "/calendars", map[string]any{"name": "Saha ekibi (Pzt–Cmt, 9 saat)", "parent_id": s.calendars["tr"],
		"working_days": []int{1, 2, 3, 4, 5, 6}, "hours_per_day": 9}, &c)
	s.calendars["field"] = c.ID
	y := s.today.Year()
	for _, cal := range []string{"tr", "kr"} {
		for _, yr := range []int{y - 1, y, y + 1} {
			s.must(admin, "POST", "/calendars/"+s.calendars[cal]+"/holidays", map[string]int{"year": yr}, nil)
		}
	}
	// Religious holidays move every year: entered by hand, as an admin would.
	bayram := map[string]string{
		"2026-03-19": "Ramazan Bayramı arifesi (yarım gün)", "2026-03-20": "Ramazan Bayramı", "2026-03-21": "Ramazan Bayramı", "2026-03-22": "Ramazan Bayramı",
		"2026-05-26": "Kurban Bayramı arifesi (yarım gün)", "2026-05-27": "Kurban Bayramı", "2026-05-28": "Kurban Bayramı", "2026-05-29": "Kurban Bayramı", "2026-05-30": "Kurban Bayramı",
		"2027-03-08": "Ramazan Bayramı arifesi (yarım gün)", "2027-03-09": "Ramazan Bayramı", "2027-03-10": "Ramazan Bayramı", "2027-03-11": "Ramazan Bayramı",
		"2027-05-15": "Kurban Bayramı arifesi (yarım gün)", "2027-05-16": "Kurban Bayramı", "2027-05-17": "Kurban Bayramı", "2027-05-18": "Kurban Bayramı", "2027-05-19": "Kurban Bayramı",
	}
	for d, note := range bayram {
		body := map[string]any{"working": false, "note": note}
		if strings.Contains(note, "arifesi") {
			body = map[string]any{"working": true, "hours": 4, "note": note}
		}
		s.must(admin, "PUT", "/calendars/"+s.calendars["tr"]+"/days/"+d, body, nil)
	}
	// Year-end half day and a make-up Saturday.
	s.must(admin, "PUT", "/calendars/"+s.calendars["tr"]+"/days/"+fmt.Sprintf("%d-12-31", y), map[string]any{"working": true, "hours": 4, "note": "Yılbaşı öncesi yarım gün"}, nil)

	s.sql(func(tx pgx.Tx) error {
		rows, err := tx.Query(s.ctx, `SELECT c.id::text, e.day::text FROM calendar_exception e JOIN calendar c ON c.id = e.calendar_id WHERE NOT e.is_working`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, day string
			if err := rows.Scan(&id, &day); err != nil {
				return err
			}
			if s.holidays[id] == nil {
				s.holidays[id] = map[string]bool{}
			}
			s.holidays[id][day] = true
		}
		return rows.Err()
	})
	// The field calendar inherits Turkish holidays from its parent.
	s.holidays[s.calendars["field"]] = s.holidays[s.calendars["tr"]]
}

// working reports whether day is a working day for a person (their calendar).
func (s *seeder) working(personKey string, d time.Time) bool {
	cal := s.calendars["tr"]
	for _, p := range people {
		if p.key == personKey && p.calendar != "" {
			cal = s.calendars[p.calendar]
		}
	}
	if weekend(d) || s.holidays[cal][ds(d)] {
		return false
	}
	return !s.leaves[personKey][ds(d)]
}

// ---------------------------------------------------------------- resources

func (s *seeder) setupResources() {
	s.step("resources linked to users")
	admin := s.as("ahmet")
	for _, p := range people {
		if p.resRole == "" {
			continue
		}
		body := map[string]any{"user_id": s.users[p.key].id, "display_name": p.name, "role_name": p.resRole, "department": p.dept}
		if p.capacity > 0 {
			body["daily_capacity_hours"] = p.capacity
		}
		var r struct{ ID string }
		s.must(admin, "POST", "/resources", body, &r)
		s.resources[p.key] = r.ID
		if p.calendar != "" {
			s.must(admin, "PATCH", "/resources/"+r.ID, map[string]any{"calendar_id": s.calendars[p.calendar]}, nil)
		}
	}
	for _, g := range genericResources {
		var r struct{ ID string }
		s.must(admin, "POST", "/resources", map[string]any{"display_name": g.name, "role_name": g.role, "department": g.dept, "daily_capacity_hours": g.capacity}, &r)
		s.resources[g.key] = r.ID
	}
	s.must(admin, "PATCH", "/resources/"+s.resources["saha"], map[string]any{"calendar_id": s.calendars["field"]}, nil)
}

// ---------------------------------------------------------------- rates, FX, policy, templates

func (s *seeder) setupFinance() {
	s.step("rate cards, exchange rates, time policy, hakediş templates")
	admin := s.as("ahmet")
	y := s.today.Year()
	raise := fmt.Sprintf("%d-07-01", y)
	before := fmt.Sprintf("%d-06-30", y)
	from := fmt.Sprintf("%d-01-01", y-1)
	for _, r := range roleRates {
		s.must(admin, "POST", "/rate-cards", map[string]any{"role_name": r.role, "cost_rate": r.cost1, "bill_rate": r.bill1, "currency": "TRY", "valid_from": from, "valid_to": before}, nil)
		s.must(admin, "POST", "/rate-cards", map[string]any{"role_name": r.role, "cost_rate": r.cost2, "bill_rate": r.bill2, "currency": "TRY", "valid_from": raise}, nil)
	}
	// Person rates: a senior consultant above her role rate, a developer paid in USD.
	s.must(admin, "POST", "/rate-cards", map[string]any{"resource_id": s.resources["gizem"], "cost_rate": 1650, "bill_rate": 2900, "currency": "TRY", "valid_from": raise}, nil)
	s.must(admin, "POST", "/rate-cards", map[string]any{"resource_id": s.resources["kim"], "cost_rate": 38, "bill_rate": 65, "currency": "USD", "valid_from": from}, nil)
	s.must(admin, "POST", "/rate-cards", map[string]any{"resource_id": s.resources["testpro"], "cost_rate": 650, "bill_rate": 1100, "currency": "TRY", "valid_from": from}, nil)

	// Monthly USD/TRY, EUR/TRY and EUR/USD from 18 months back to next month.
	start := monthStart(s.today).AddDate(0, -18, 0)
	usd, eur := 39.2, 44.9
	finance := s.as("serkan")
	for m := start; !m.After(monthStart(s.today).AddDate(0, 1, 0)); m = m.AddDate(0, 1, 0) {
		who := admin
		if m.After(s.today.AddDate(0, -4, 0)) {
			who = finance // the finance role keeps the table up to date lately
		}
		s.must(who, "PUT", "/fx-rates", map[string]any{"base": "USD", "quote": "TRY", "rate_date": ds(m), "rate": round2(usd)}, nil)
		s.must(who, "PUT", "/fx-rates", map[string]any{"base": "EUR", "quote": "TRY", "rate_date": ds(m), "rate": round2(eur)}, nil)
		s.must(who, "PUT", "/fx-rates", map[string]any{"base": "EUR", "quote": "USD", "rate_date": ds(m), "rate": round2(eur / usd)}, nil)
		usd *= 1.0105
		eur *= 1.0112
	}

	s.must(admin, "PUT", "/time-policy", map[string]any{"auto_close_day": 5, "overtime_daily_hours": nil, "overtime_non_working": true,
		"overtime_rate": 1.5}, nil)
	// Overtime goes to the PMO in every project (ADR 0055); the other steps keep the built-in defaults.
	s.must(admin, "PUT", "/approval-rules", map[string]any{"rules": map[string]any{"overtime": []string{"pmo"}}}, nil)

	tpl := func(name, desc string, lines []map[string]any) {
		s.must(admin, "POST", "/billing-templates", map[string]any{"name": name, "description": desc, "lines": lines}, nil)
	}
	line := func(name, kind string, pct, pos float64, off int) map[string]any {
		return map[string]any{"name": name, "kind": kind, "percent": pct, "position": pos, "offset_days": off}
	}
	tpl("Standart: %20 avans + 3 ara + %20 kesin", "Kamu ve kurumsal sözleşmelerin çoğu bu yapıda.", []map[string]any{
		line("Avans", "advance", 20, 0, 0), line("1. ara hakediş", "progress", 20, 25, 0), line("2. ara hakediş", "progress", 20, 50, 0),
		line("3. ara hakediş", "progress", 20, 75, 0), line("Kesin hakediş", "final", 20, 100, 30)})
	tpl("Aylık eşit hakediş (6 ay)", "Altı eşit aylık ödeme; kesin hakediş yok.", []map[string]any{
		line("1. ay", "progress", 16.67, 16.67, 0), line("2. ay", "progress", 16.67, 33.33, 0), line("3. ay", "progress", 16.67, 50, 0),
		line("4. ay", "progress", 16.67, 66.67, 0), line("5. ay", "progress", 16.66, 83.33, 0), line("6. ay", "final", 16.66, 100, 0)})
	tpl("Kilometre taşı bazlı (30/40/30)", "Analiz onayı, UAT onayı ve canlıya geçişte ödeme.", []map[string]any{
		line("Analiz onayı", "progress", 30, 30, 0), line("UAT onayı", "progress", 40, 80, 0), line("Canlıya geçiş", "final", 30, 100, 0)})
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// ---------------------------------------------------------------- leave

func (s *seeder) setupLeaves() {
	s.step("leave")
	elif := s.as("elif")
	add := func(key string, from, to time.Time, kind, note string) {
		body := map[string]any{"start_date": ds(from), "end_date": ds(to), "kind": kind, "note": note, "resource": s.resources[key]}
		s.must(elif, "POST", "/leaves", body, nil)
		if s.leaves[key] == nil {
			s.leaves[key] = map[string]bool{}
		}
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			s.leaves[key][ds(d)] = true
		}
	}
	m := monday(s.today)
	add("mehmet", m.AddDate(0, 0, -70), m.AddDate(0, 0, -66), "annual", "Yıllık izin")
	add("zeynep", m.AddDate(0, 0, -35), m.AddDate(0, 0, -34), "sick", "Rapor")
	add("fatma", m.AddDate(0, 0, -21), m.AddDate(0, 0, -17), "annual", "Yıllık izin")
	add("emre", m.AddDate(0, 0, -98), m.AddDate(0, 0, -94), "training", "AWS Solutions Architect eğitimi")
	add("gizem", m.AddDate(0, 0, -119), m.AddDate(0, 0, -112), "annual", "Yaz tatili")
	add("kerem", m.AddDate(0, 0, 8), m.AddDate(0, 0, 11), "annual", "Yılbaşı izni")
	add("ayse", m.AddDate(0, 0, 7), m.AddDate(0, 0, 11), "annual", "Yılbaşı izni")
	add("murat", m.AddDate(0, 0, 14), m.AddDate(0, 0, 18), "annual", "Yıllık izin")
	add("kim", m.AddDate(0, 0, 21), m.AddDate(0, 0, 25), "annual", "Seollal (Kore yeni yılı) öncesi izin")
	add("deniz", m.AddDate(0, 0, -3), m.AddDate(0, 0, -3), "other", "Taşınma")
	// Own leave, entered by the person.
	s.must(s.as("oguz"), "POST", "/leaves", map[string]any{"start_date": ds(m.AddDate(0, 0, 28)), "end_date": ds(m.AddDate(0, 0, 29)), "kind": "annual", "note": "Kişisel"}, nil)
}

// ---------------------------------------------------------------- portfolios

var portfolioIDs = map[string]string{}

func (s *seeder) setupPortfolios() {
	s.step("portfolios and programs")
	elif := s.as("elif")
	mk := func(key, kind, name, parent, owner string) {
		body := map[string]any{"kind": kind, "name": name, "owner_id": s.users[owner].id}
		if parent != "" {
			body["parent_id"] = portfolioIDs[parent]
		}
		var out struct{ ID string }
		s.must(elif, "POST", "/portfolios", body, &out)
		portfolioIDs[key] = out.ID
	}
	mk("kurumsal", "portfolio", "Kurumsal Dönüşüm Portföyü", "", "elif")
	mk("erp", "program", "ERP ve Üretim Programı", "kurumsal", "burak")
	mk("altyapi", "program", "Altyapı Modernizasyonu", "kurumsal", "can")
	mk("dijital", "portfolio", "Dijital Ürünler Portföyü", "", "derya")
	mk("musteri", "program", "Müşteri Deneyimi Programı", "dijital", "selin")
}
