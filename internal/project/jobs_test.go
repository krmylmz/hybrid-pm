package project

import (
	"strings"
	"testing"
)

func TestMailFor(t *testing.T) {
	body, actor := "Please review", "Elif"
	s, text := mailFor("en", "mention", "APP-6 Upload", &body, &actor, "https://pm.example.com/")
	if s != "[Hybrid PM] You were mentioned: APP-6 Upload" {
		t.Fatalf("subject %q", s)
	}
	for _, want := range []string{"Please review", "By: Elif", "Open: https://pm.example.com/"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text misses %q:\n%s", want, text)
		}
	}
	// Unknown locale falls back to Turkish; no link without PUBLIC_URL.
	s, text = mailFor("de", "deadline_soon", "APP-1 X", nil, nil, "")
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
