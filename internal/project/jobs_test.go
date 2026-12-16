package project

import (
	"strings"
	"testing"
)

func TestMailFor(t *testing.T) {
	body, actor := "Please review", "Elif"
	s, text := mailFor("en", "mention", "APP-6 Upload", &body, &actor, nil, "https://pm.example.com/")
	if s != "[Hybrid PM] You were mentioned: APP-6 Upload" {
		t.Fatalf("subject %q", s)
	}
	for _, want := range []string{"Please review", "By: Elif", "Open: https://pm.example.com/"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text misses %q:\n%s", want, text)
		}
	}
	// Unknown locale falls back to Turkish; no link without PUBLIC_URL.
	s, text = mailFor("de", "deadline_soon", "APP-1 X", nil, nil, nil, "")
	if s != "[Hybrid PM] Son tarih yaklaşıyor: APP-1 X" || strings.Contains(text, "Aç:") {
		t.Fatalf("fallback: %q %q", s, text)
	}
}

func TestWorstPct(t *testing.T) {
	a, b := 80.0, 120.0
	if got := worstPct(BudgetFigures{PlannedPct: &a, ActualHoursPct: &b}); got != 120 {
		t.Fatalf("worst %v", got)
	}
}

// Notification wording (ADR 0042): params are worded per locale, the
// stored text is the fallback.
func TestRenderNote(t *testing.T) {
	cases := []struct {
		locale, kind string
		params       map[string]any
		title, body  string
	}{
		{"en", "status", map[string]any{"from": "Yapılacak", "to": "QA"}, "T", "To do → QA"},
		{"tr", "status", map[string]any{"from": "Yapılacak", "to": "Tamamlandı"}, "T", "Yapılacak → Tamamlandı"},
		{"en", "deadline_soon", map[string]any{"date": "2027-01-15"}, "T", "Due: 15/01/2027"},
		{"tr", "milestone_soon", map[string]any{"date": "2027-01-15"}, "T", "Tarih: 15.01.2027"},
		{"en", "budget_threshold", map[string]any{"level": "red", "pct": 120.5, "threshold": 100.0}, "T", "Alert threshold: 120.5% of the budget used (threshold 100%)"},
		{"tr", "budget_threshold", map[string]any{"level": "amber", "pct": 85.0, "threshold": 80.0}, "T", "Uyarı eşiği: bütçenin %85 kadarı kullanıldı (eşik %80)"},
		{"en", "time_submitted", map[string]any{"who": "Ali", "project": "HPM", "from": "2027-01-04", "to": "2027-01-10", "entries": 3.0, "hours": 22.5}, "Ali · HPM · 04/01/2027–10/01/2027", "3 entries · 22.5 h"},
		{"tr", "time_approved", map[string]any{"entries": 2.0, "hours": 7.5}, "T", "2 kayıt · 7,5 saat"},
	}
	for _, c := range cases {
		title, body := renderNote(c.locale, c.kind, "T", nil, c.params)
		if title != c.title || body == nil || *body != c.body {
			t.Errorf("%s %s: %q / %v", c.locale, c.kind, title, body)
			if body != nil {
				t.Errorf("  body %q", *body)
			}
		}
	}
	reason := "missing note"
	title, body := renderNote("en", "time_rejected", "x", &reason, map[string]any{"item": "HPM-1 A", "date": "2027-01-05"})
	if title != "HPM-1 A · 05/01/2027" || *body != reason {
		t.Fatalf("rejected: %q %q", title, *body)
	}
	if title, body := renderNote("en", "mention", "x", &reason, nil); title != "x" || body != &reason {
		t.Fatalf("no params: %q", title)
	}
}
