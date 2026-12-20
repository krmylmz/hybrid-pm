package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// workPlan is the time one person spends on one item over a window.
type workPlan struct {
	project, key, title string
	who                 string
	from, to            time.Time
	hours               float64
	activity            string
}

var activityByRole = map[string]string{
	"İş Analisti": "analysis", "Test Uzmanı": "test", "Proje Yöneticisi": "meeting", "DevOps Mühendisi": "support",
	"ERP Danışmanı": "analysis", "UI/UX Tasarımcı": "development",
}

// planTime records how much each person has worked on each started item.
func (s *seeder) planTime(p *proj) {
	userKey := map[string]string{}
	for k, u := range s.users {
		userKey[u.id] = k
	}
	yesterday := s.today.AddDate(0, 0, -1)
	for _, it := range p.items {
		if it.summary || it.Type == "milestone" || it.Type == "epic" || it.Status == "todo" || it.StartDate == nil || it.FinishDate == nil {
			continue
		}
		from, to := pd(*it.StartDate), pd(*it.FinishDate)
		if from.After(yesterday) {
			continue
		}
		done := it.Status == "done"
		if !done || to.After(yesterday) {
			to = yesterday
		}
		var who []string
		var total float64
		switch {
		case it.spec != nil:
			who, total = it.spec.who, it.spec.plannedHours()
		case it.AssigneeID != nil && it.EstimateHours != nil:
			who, total = []string{userKey[*it.AssigneeID]}, *it.EstimateHours
		}
		if len(who) == 0 || total == 0 {
			continue
		}
		share := 1.0
		if !done {
			share = 0.5
			if it.PercentComplete != nil {
				share = float64(*it.PercentComplete) / 100
			}
		}
		f := 0.9 + 0.35*hashf(it.Key)
		for _, w := range who {
			if _, ok := s.users[w]; !ok || s.resources[w] == "" {
				continue // external resources do not log time
			}
			act := activityByRole[s.users[w].p.resRole]
			if act == "" {
				act = "development"
			}
			low := strings.ToLower(it.Title)
			if strings.Contains(low, "test") || strings.Contains(low, "uat") {
				act = "test"
			}
			if it.Type == "bug" {
				act = "support"
			}
			s.plans = append(s.plans, workPlan{project: p.spec.key, key: it.Key, title: it.Title, who: w, from: from, to: to,
				hours: math.Round(total / float64(len(who)) * share * f), activity: act})
		}
	}
}

var overtimeFolks = map[string]bool{"mehmet": true, "emre": true, "kerem": true, "murat": true}

var notes = map[string][]string{
	"analysis":    {"Atölye ve dokümantasyon", "Süreç görüşmesi", "Gereksinim netleştirme"},
	"development": {"Geliştirme", "Kod incelemesi düzeltmeleri", "Birim testleri yazıldı", ""},
	"test":        {"Test senaryoları koşuldu", "Hata kayıtları açıldı", "Regresyon testi"},
	"meeting":     {"Durum toplantısı", "Müşteri toplantısı", "Planlama"},
	"support":     {"Ortam kurulumu", "Hata analizi", "Dağıtım ve izleme"},
}

// logTime writes the plans day by day as each person, at most a working
// day each (sometimes overtime), skipping weekends, holidays and leave.
func (s *seeder) logTime() {
	s.step("time entries")
	byWho := map[string][]*workPlan{}
	for i := range s.plans {
		byWho[s.plans[i].who] = append(byWho[s.plans[i].who], &s.plans[i])
	}
	whos := make([]string, 0, len(byWho))
	for w := range byWho {
		whos = append(whos, w)
	}
	sort.Strings(whos)
	total, entries := 0.0, 0
	planned := 0.0
	for _, pl := range s.plans {
		planned += pl.hours
	}
	s.printf("    %d plans, %.0f hours planned\n", len(s.plans), planned)
	blockedFrom := pd(fmt.Sprintf("%d-11-28", s.today.Year()))
	for _, w := range whos {
		u := s.as(w)
		plans := byWho[w]
		first := s.today
		for _, pl := range plans {
			if pl.from.Before(first) {
				first = pl.from
			}
		}
		left := map[*workPlan]float64{}
		for _, pl := range plans {
			left[pl] = pl.hours
		}
		for d := first; d.Before(s.today); d = d.AddDate(0, 0, 1) {
			if w == "tolga" && !d.Before(blockedFrom) {
				break
			}
			saturday := d.Weekday() == time.Saturday
			if !s.working(w, d) && !(saturday && w == "kerem") {
				continue
			}
			var act []*workPlan
			for _, pl := range plans {
				if !d.Before(pl.from) && !d.After(pl.to) && left[pl] >= 0.5 {
					if saturday && !strings.Contains(pl.title, "Dalga") {
						continue
					}
					act = append(act, pl)
				}
			}
			if len(act) == 0 {
				continue
			}
			// Weight by what is left per remaining working day of each window;
			// together that is the day's need (part-time work logs less).
			weights := make([]float64, len(act))
			sumW := 0.0
			for i, pl := range act {
				days := max(1, workdaysBetween(d, pl.to))
				weights[i] = left[pl] / float64(days)
				sumW += weights[i]
			}
			day := 8.0
			r := hashf(w + ds(d))
			switch {
			case saturday:
				day = 6
			case overtimeFolks[w] && r < 0.06:
				day = 10
			case r > 0.9:
				day = 7
			}
			day = math.Max(1, math.Min(day, math.Round(sumW*2)/2))
			rest := day
			for i, pl := range act {
				h := day * weights[i] / sumW
				if i == len(act)-1 {
					h = rest
				}
				h = math.Min(math.Round(h*2)/2, left[pl])
				h = math.Min(h, rest)
				if h < 0.5 {
					continue
				}
				rest -= h
				left[pl] -= h
				ns := notes[pl.activity]
				note := ns[int(hashf(pl.key+ds(d))*float64(len(ns)))]
				body := map[string]any{"work_item": pl.key, "date": ds(d), "hours": h, "activity_type": pl.activity}
				if note != "" {
					body["note"] = note
				}
				if saturday {
					body["note"] = "Hafta sonu kesinti penceresi"
				}
				s.must(u, "POST", "/time-entries", body, nil)
				total += h
				entries++
			}
		}
	}
	s.printf("    %d entries, %.0f hours\n", entries, total)
}

type entry struct {
	ID            string  `json:"id"`
	ProjectKey    string  `json:"project_key"`
	ResourceID    string  `json:"resource_id"`
	Date          string  `json:"date"`
	Status        string  `json:"status"`
	OvertimeHours float64 `json:"overtime_hours"`
	WorkItemKey   string  `json:"work_item_key"`
}

// approveTime submits every week, then project managers approve up to last
// week; PMO approves overtime and the managers' own time; this week waits.
func (s *seeder) approveTime() {
	s.step("timesheet submit, approve, reject")
	thisWeek := monday(s.today)
	draftThisWeek := map[string]bool{"murat": true, "deniz": true}
	byWho := map[string]bool{}
	for _, pl := range s.plans {
		byWho[pl.who] = true
	}
	for w := range byWho {
		if w == "tolga" {
			continue // submitted below, before he left
		}
		u := s.as(w)
		for wk := monday(s.today.AddDate(0, -8, 0)); !wk.After(thisWeek); wk = wk.AddDate(0, 0, 7) {
			if wk.Equal(thisWeek) && draftThisWeek[w] {
				continue
			}
			s.must(u, "POST", "/timesheet/submit", map[string]string{"week": ds(wk)}, nil)
		}
	}
	// Earlier weeks were submitted long ago: submit all of them too.
	for w := range byWho {
		u := s.as(w)
		first := s.today
		for _, pl := range s.plans {
			if pl.who == w && pl.from.Before(first) {
				first = pl.from
			}
		}
		for wk := monday(first); wk.Before(monday(s.today.AddDate(0, -8, 0))); wk = wk.AddDate(0, 0, 7) {
			s.must(u, "POST", "/timesheet/submit", map[string]string{"week": ds(wk)}, nil)
		}
		if w == "tolga" {
			for wk := monday(s.today.AddDate(0, -8, 0)); wk.Before(thisWeek); wk = wk.AddDate(0, 0, 7) {
				s.must(u, "POST", "/timesheet/submit", map[string]string{"week": ds(wk)}, nil)
			}
		}
	}
	// One rejection: an entry booked on the wrong item last week.
	burak := s.as("burak")
	var pending struct{ Items []entry }
	s.must(burak, "GET", "/time-approvals", nil, &pending)
	lastWeek := thisWeek.AddDate(0, 0, -7)
	for _, e := range pending.Items {
		if e.ProjectKey == "ERP" && e.ResourceID == s.resources["emre"] && pd(e.Date).Equal(lastWeek.AddDate(0, 0, 2)) && e.OvertimeHours == 0 {
			s.must(burak, "POST", "/time-approvals", map[string]any{"ids": []string{e.ID}, "action": "reject",
				"note": "Bu saatler e-Fatura entegrasyonuna değil, hata giderme işine girilmeli. Lütfen düzeltip tekrar gönder."}, nil)
			break
		}
	}
	approve := func(approver string, ok func(e entry) bool) int {
		u := s.as(approver)
		var pend struct{ Items []entry }
		s.must(u, "GET", "/time-approvals", nil, &pend)
		var ids []string
		for _, e := range pend.Items {
			if e.Status == "submitted" && pd(e.Date).Before(thisWeek) && e.ResourceID != s.resources[approver] && ok(e) {
				ids = append(ids, e.ID)
			}
		}
		for len(ids) > 0 {
			n := min(len(ids), 1000)
			s.must(u, "POST", "/time-approvals", map[string]any{"ids": ids[:n], "action": "approve"}, nil)
			ids = ids[n:]
		}
		return len(ids)
	}
	pms := map[string]bool{}
	for _, pm := range s.approvers {
		pms[pm] = true
	}
	for pm := range pms {
		approve(pm, func(e entry) bool { return s.approvers[e.ProjectKey] == pm && e.OvertimeHours == 0 })
	}
	approve("elif", func(entry) bool { return true })
	approve("ahmet", func(entry) bool { return true })
}
