package main

// approvalFlow gives a few projects their own approval rules (ADR 0055) and
// shows what follows: budget changes that were approved, rejected and are
// still waiting, and months a project closed on its own.
func (s *seeder) approvalFlow() {
	s.step("approval rules, budget changes for approval, project month close")
	elif := s.as("elif")
	rules := func(key string, r map[string]any) {
		s.must(elif, "PUT", "/projects/"+key+"/approval-rules", map[string]any{"rules": r}, nil)
	}
	portfolio, program := []string{"portfolio"}, []string{"program"}
	rules("SHOP", map[string]any{"budget_define": portfolio, "budget_increase": portfolio, "period": []string{"pm", "portfolio"}})
	rules("PORT", map[string]any{"budget_increase": program, "budget_decrease": program, "period": program})
	rules("ERP", map[string]any{"budget_increase": portfolio, "billing": []string{"portfolio", "pmo"}})
	rules("LOJ", map[string]any{"budget_increase": portfolio})

	type line struct {
		ID, Category, Label string
		Amount              float64
	}
	// raise asks for a larger amount on the project's first line.
	raise := func(pm, key string, factor float64) string {
		var b struct{ Lines []line }
		s.must(s.as(pm), "GET", "/projects/"+key+"/budget", nil, &b)
		if len(b.Lines) == 0 {
			fatal("%s has no budget line to raise", key)
		}
		var c struct{ ID, Status string }
		s.must(s.as(pm), "PATCH", "/budget-lines/"+b.Lines[0].ID, map[string]any{"amount": roundTo(b.Lines[0].Amount * factor)}, &c)
		if c.Status != "pending" {
			fatal("%s: the budget raise did not wait for approval", key)
		}
		return c.ID
	}
	decide := func(who, id, action, note string) {
		s.must(s.as(who), "POST", "/budget-changes/"+id+"/decide", map[string]any{"action": action, "note": note}, nil)
	}
	var added struct{ ID string }
	s.must(s.as("ayse"), "POST", "/projects/SHOP/budget-lines", map[string]any{"category": "expense", "label": "Yük testi aracı lisansı", "amount": 145000}, &added)
	decide("derya", added.ID, "approve", "")
	decide("derya", raise("ayse", "SHOP", 1.4), "reject", "Artış çok yüksek; kapsamı daraltıp yeniden isteyin.")
	raise("ayse", "SHOP", 1.12)
	raise("ayse", "PORT", 1.15)
	raise("can", "LOJ", 1.08)

	// The two months before the last one: closed by the project manager.
	for i := 3; i >= 2; i-- {
		month := monthStart(s.today).AddDate(0, -i, 0).Format("2006-01")
		s.must(s.as("ayse"), "POST", "/projects/SHOP/time-periods/"+month+"/close", map[string]any{"force": true}, nil)
	}
}
