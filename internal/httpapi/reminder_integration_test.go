package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/mail"
	"github.com/krmylmz/hybrid-pm/internal/project"
)

type failingSender struct{}

func (failingSender) Send(context.Context, mail.Message) error { return errors.New("smtp down") }

// Reminders (FR-904), budget threshold alerts and notification e-mail
// delivery (FR-902), run as the background job does.
func TestRemindersAndEmail(t *testing.T) {
	box := make(outbox, 50)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "Mobil"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "p@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+pmID, map[string]any{"role": "pm"}, nil)

	now := time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC) // Monday
	var soon, later, done, ms item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "Soon", "deadline": "2027-03-03", "assignee_id": devID}, &soon)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "Later", "deadline": "2027-03-10", "assignee_id": devID}, &later)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "Done", "deadline": "2027-03-02", "assignee_id": devID, "status": "done"}, &done)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "milestone", "title": "Go-live", "finish_date": "2027-03-06"}, &ms)

	// Budget: 40 planned hours against a 20-hour labor line = red.
	var res struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev"}, &res)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+later.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 40}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/budget-lines", map[string]any{"category": "labor", "label": "Dev", "amount": 1000, "hours": 20}, nil)

	svc := &project.Service{Pool: e.pool}
	ctx := context.Background()
	n, err := svc.RunReminders(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if n2, err := svc.RunReminders(ctx, now); err != nil || n2 != 0 {
		t.Fatalf("second run added %d (%v); want idempotent", n2, err)
	}
	var p notifPage
	dev.must(http.StatusOK, "GET", "/api/v1/notifications?unread=true", nil, &p)
	if k := kinds(p); k["deadline_soon"] != 1 || p.Items[0].WorkItemKey == nil {
		t.Fatalf("dev reminders (%d new): %+v", n, p)
	}
	for _, x := range p.Items {
		if x.Kind == "deadline_soon" && (*x.WorkItemKey != soon.Key || x.Body == nil || *x.Body != "2027-03-03" || x.Params["date"] != "2027-03-03") {
			t.Fatalf("deadline reminder: %+v", x)
		}
	}
	pm.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if k := kinds(p); k["milestone_soon"] != 1 || k["budget_threshold"] != 1 {
		t.Fatalf("pm reminders: %+v", p)
	}
	for _, x := range p.Items {
		if x.Kind == "budget_threshold" && (x.Body == nil || !strings.HasPrefix(*x.Body, "red: 200 %") || x.Params["level"] != "red") {
			t.Fatalf("budget alert: %+v", x)
		}
	}
	// Moving the deadline re-arms the reminder for the new date.
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+soon.Key, map[string]any{"deadline": "2027-03-02"}, nil)
	if n, _ := svc.RunReminders(ctx, now); n != 1 {
		t.Fatalf("moved deadline: %d new", n)
	}

	// E-mail: failures stay pending; then the queue drains once.
	for len(box) > 0 {
		<-box
	}
	if _, err := svc.SendEmails(ctx, failingSender{}, "https://pm.example.com", time.Now()); err == nil {
		t.Fatal("failing sender: no error")
	}
	sent, err := svc.SendEmails(ctx, box, "https://pm.example.com", time.Now())
	if err != nil || sent == 0 {
		t.Fatalf("send: %d %v", sent, err)
	}
	var toDev []mail.Message
	for len(box) > 0 {
		m := <-box
		if m.To == "d@acme.test" {
			toDev = append(toDev, m)
		}
	}
	found := false
	for _, m := range toDev {
		if strings.Contains(m.Subject, "Son tarih yaklaşıyor: "+soon.Key+" Soon") && strings.Contains(m.Text, "https://pm.example.com/") {
			found = true
		}
	}
	if !found {
		t.Fatalf("dev mails: %+v", toDev)
	}
	if again, _ := svc.SendEmails(ctx, box, "", time.Now()); again != 0 {
		t.Fatalf("resent %d", again)
	}
}
