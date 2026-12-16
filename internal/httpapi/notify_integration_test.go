package httpapi

import (
	"net/http"
	"testing"
)

type notif struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Title       string         `json:"title"`
	Body        *string        `json:"body"`
	Params      map[string]any `json:"params"`
	WorkItemKey *string        `json:"work_item_key"`
	Actor       *string        `json:"actor"`
	ReadAt      *string        `json:"read_at"`
}

type notifPage struct {
	Items  []notif `json:"items"`
	Unread int     `json:"unread"`
}

func kinds(p notifPage) map[string]int {
	out := map[string]int{}
	for _, n := range p.Items {
		out[n.Kind]++
	}
	return out
}

// Notifications (FR-901..FR-903): assignment, mention, comment, status and
// rejected time; preferences, watchers, read marks and isolation.
func TestNotifications(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	rev, revID := admin.invitee(box, "r@acme.test", "member")
	viewer, viewerID := admin.invitee(box, "v@acme.test", "viewer")
	_, outID := admin.invitee(box, "o@acme.test", "member")
	for _, id := range []string{devID, revID} {
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+id, map[string]any{"role": "member"}, nil)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+viewerID, map[string]any{"role": "viewer"}, nil)

	// Assigned on create and on change; the assignee starts watching.
	var it item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "Login", "assignee_id": devID}, &it)
	var p notifPage
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if p.Unread != 1 || len(p.Items) != 1 || p.Items[0].Kind != "assigned" || p.Items[0].Title != it.Key+" Login" ||
		p.Items[0].WorkItemKey == nil || *p.Items[0].WorkItemKey != it.Key || p.Items[0].Actor == nil {
		t.Fatalf("assigned: %+v", p)
	}
	// Assigning someone outside the project tells nobody.
	var other item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "Other"}, &other)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+other.Key, map[string]any{"assignee_id": outID}, nil)

	// Viewer watches (a personal write even for read-only roles).
	var ws struct {
		Watching bool `json:"watching"`
		Items    []struct {
			UserID string `json:"user_id"`
		} `json:"items"`
	}
	viewer.must(http.StatusOK, "PUT", "/api/v1/work-items/"+it.Key+"/watch", nil, &ws)
	if !ws.Watching || len(ws.Items) != 2 {
		t.Fatalf("watchers: %+v", ws)
	}

	// Comment with a mention: rev gets "mention", dev (assignee) and viewer
	// (watcher) get "comment", the author nothing; rev now watches too.
	admin.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "@r please review", "mentions": []string{revID}}, nil)
	rev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if k := kinds(p); k["mention"] != 1 || len(p.Items) != 1 || p.Items[0].Body == nil || *p.Items[0].Body != "@r please review" {
		t.Fatalf("rev: %+v", p)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if k := kinds(p); k["comment"] != 1 || k["assigned"] != 1 {
		t.Fatalf("dev: %+v", p)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if len(p.Items) != 0 {
		t.Fatalf("author notified: %+v", p)
	}
	rev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "done"}, nil)
	rev.must(http.StatusOK, "GET", "/api/v1/work-items/"+it.Key+"/watchers", nil, &ws)
	if !ws.Watching || len(ws.Items) != 4 { // dev, viewer, admin (commented), rev
		t.Fatalf("watchers after comments: %+v", ws)
	}

	// Status change: followers except the actor.
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+it.Key, map[string]any{"status": "in_progress"}, nil)
	viewer.must(http.StatusOK, "GET", "/api/v1/notifications?unread=true", nil, &p)
	if k := kinds(p); k["status"] != 1 || k["comment"] != 2 {
		t.Fatalf("viewer: %+v", p)
	}
	for _, n := range p.Items {
		if n.Kind == "status" && (n.Body == nil || *n.Body != "Yapılacak → Devam ediyor") {
			t.Fatalf("status body: %+v", n)
		}
	}
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if kinds(p)["status"] != 0 {
		t.Fatalf("actor got own status change: %+v", p)
	}

	// Unwatch: no more comment notifications for the viewer.
	viewer.must(http.StatusOK, "DELETE", "/api/v1/work-items/"+it.Key+"/watch", nil, &ws)
	if ws.Watching {
		t.Fatalf("still watching: %+v", ws)
	}
	dev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "again"}, nil)
	viewer.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if kinds(p)["comment"] != 2 {
		t.Fatalf("unwatched viewer: %+v", p)
	}

	// Read marks: one, then all; other users' ids are ignored.
	var r struct{ Updated int }
	admin.must(http.StatusOK, "POST", "/api/v1/notifications/read", map[string]any{"ids": []string{p.Items[0].ID}}, &r)
	if r.Updated != 0 {
		t.Fatalf("marked someone else's: %+v", r)
	}
	viewer.must(http.StatusOK, "POST", "/api/v1/notifications/read", map[string]any{"ids": []string{p.Items[0].ID}}, &r)
	if r.Updated != 1 {
		t.Fatalf("read one: %+v", r)
	}
	viewer.must(http.StatusOK, "POST", "/api/v1/notifications/read", map[string]any{"all": true}, &r)
	viewer.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if p.Unread != 0 || len(p.Items) != 3 {
		t.Fatalf("after read all: %+v", p)
	}
	var er errResp
	if got := viewer.do("POST", "/api/v1/notifications/read", map[string]any{}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("empty read: %d", got)
	}

	// Preferences: defaults, then in-app off for comments = no comment rows.
	var prefs struct {
		Items []struct {
			Kind  string `json:"kind"`
			InApp bool   `json:"in_app"`
			Email bool   `json:"email"`
		} `json:"items"`
	}
	rev.must(http.StatusOK, "GET", "/api/v1/notification-prefs", nil, &prefs)
	if len(prefs.Items) != 13 || prefs.Items[0].Kind != "mention" || !prefs.Items[0].Email || prefs.Items[2].Kind != "comment" || prefs.Items[2].Email {
		t.Fatalf("default prefs: %+v", prefs)
	}
	rev.must(http.StatusOK, "PUT", "/api/v1/notification-prefs", map[string]any{"items": []map[string]any{{"kind": "comment", "in_app": false, "email": false}}}, &prefs)
	if prefs.Items[2].InApp {
		t.Fatalf("pref not saved: %+v", prefs)
	}
	if got := rev.do("PUT", "/api/v1/notification-prefs", map[string]any{"items": []map[string]any{{"kind": "party"}}}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("unknown kind: %d", got)
	}
	rev.must(http.StatusOK, "POST", "/api/v1/notifications/read", map[string]any{"all": true}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "third"}, nil)
	rev.must(http.StatusOK, "GET", "/api/v1/notifications?unread=true", nil, &p)
	if len(p.Items) != 0 {
		t.Fatalf("muted comments delivered: %+v", p)
	}

	// Rejected time reaches the entry's owner with the reason.
	var te struct{ ID string }
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": it.Key, "date": "2027-01-05", "hours": 2}, &te)
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2027-01-04"}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"ids": []string{te.ID}, "action": "reject", "note": "wrong item"}, nil)
	dev.must(http.StatusOK, "GET", "/api/v1/notifications?unread=true", nil, &p)
	found := false
	for _, n := range p.Items {
		if n.Kind == "time_rejected" && n.Body != nil && *n.Body == "wrong item" {
			found = true
		}
	}
	if !found {
		t.Fatalf("time_rejected: %+v", p)
	}

	// Tenant isolation: another tenant sees nothing and cannot watch.
	beta := e.client()
	beta.signup("beta")
	beta.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &p)
	if len(p.Items) != 0 {
		t.Fatalf("beta: %+v", p)
	}
	if got := beta.do("PUT", "/api/v1/work-items/"+it.Key+"/watch", nil, nil); got != http.StatusNotFound {
		t.Fatalf("beta watch: %d", got)
	}
}
