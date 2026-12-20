package main

import (
	"math"
	"sort"
)

// projectFinish is the latest finish of the project's items.
func (p *proj) finish() string {
	f := p.start
	for _, it := range p.items {
		if it.FinishDate != nil && *it.FinishDate > f {
			f = *it.FinishDate
		}
	}
	return f
}

// billingFlow: contracts, hakediş plans from templates, other costs, and
// approval (finance) of the billings whose date has passed, in order.
func (s *seeder) billingFlow() {
	s.step("hakediş: contracts, plans, other costs, approvals")
	var templates struct {
		Items []struct{ ID, Name string }
	}
	s.must(s.as("elif"), "GET", "/billing-templates", nil, &templates)
	tplID := map[string]string{}
	for _, t := range templates.Items {
		tplID[t.Name] = t.ID
	}
	for _, p := range s.order {
		sp := p.spec
		pm := s.as(sp.pm)
		for _, c := range sp.costs {
			d := monday(s.today).AddDate(0, 0, 7*c.weeks+2)
			s.must(pm, "POST", "/projects/"+sp.key+"/cost-entries", map[string]any{"date": ds(d), "category": c.category,
				"description": c.desc, "amount": c.amount, "currency": c.currency}, nil)
		}
		c := sp.contract
		if c == nil {
			continue
		}
		end := p.finish()
		cost, hours := s.plannedCost(p)
		manDays := math.Round(hours / 8)
		body := map[string]any{"contract_value": roundTo((cost + c.other) * c.margin), "man_days": manDays,
			"target_day_rate": roundTo(cost / manDays * 0.97), "other_costs": c.other, "start_date": p.start, "end_date": end}
		if c.currency != "" {
			body["currency"] = c.currency
		}
		if c.note != "" {
			body["note"] = c.note
		}
		s.must(pm, "PUT", "/projects/"+sp.key+"/contract", body, nil)
		s.must(pm, "POST", "/projects/"+sp.key+"/billing-templates/"+tplID[c.template]+"/apply", map[string]any{"replace": true}, nil)
		var bill struct {
			Billings []struct {
				ID      string `json:"id"`
				DueDate string `json:"due_date"`
				Seq     int    `json:"seq"`
				Name    string `json:"name"`
			}
		}
		s.must(pm, "GET", "/projects/"+sp.key+"/billing", nil, &bill)
		bs := bill.Billings
		sort.Slice(bs, func(i, j int) bool {
			return bs[i].DueDate < bs[j].DueDate || bs[i].DueDate == bs[j].DueDate && bs[i].Seq < bs[j].Seq
		})
		approver := s.as("serkan") // the finance role approves hakediş
		for _, b := range bs {
			if !pd(b.DueDate).Before(monday(s.today)) {
				break
			}
			err := s.call(approver, "POST", "/billings/"+b.ID+"/approve", map[string]any{}, nil)
			if ae, ok := err.(*apiError); ok && ae.Status == 403 {
				err = s.call(s.as("elif"), "POST", "/billings/"+b.ID+"/approve", map[string]any{}, nil)
			}
			if err != nil {
				s.printf("    %s %s not approved: %v\n", sp.key, b.Name, err)
				break
			}
		}
	}
}

// closePeriods closes every month that has ended (PMO), and shows a reopen
// with a reason on one of them (admin).
func (s *seeder) closePeriods() {
	s.step("month-end close")
	first := s.today
	for _, pl := range s.plans {
		if pl.from.Before(first) {
			first = pl.from
		}
	}
	elif, ahmet := s.as("elif"), s.as("ahmet")
	var reopened string
	for m := monthStart(first); m.Before(monthStart(s.today)); m = m.AddDate(0, 1, 0) {
		month := m.Format("2006-01")
		if err := s.call(elif, "POST", "/time-periods/"+month+"/close", map[string]any{}, nil); err != nil {
			s.must(elif, "POST", "/time-periods/"+month+"/close", map[string]any{"force": true}, nil)
		}
		if m.Equal(monthStart(s.today).AddDate(0, -3, 0)) {
			reopened = month
		}
	}
	if reopened != "" {
		s.must(ahmet, "POST", "/time-periods/"+reopened+"/reopen", map[string]any{"reason": "Taşeron faturasıyla mutabakat için geç gelen düzeltme"}, nil)
		s.must(elif, "POST", "/time-periods/"+reopened+"/close", map[string]any{"force": true}, nil)
	}
}
