package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

type helpResp struct {
	ID       string  `json:"id"`
	Status   string  `json:"status"`
	Urgency  string  `json:"urgency"`
	Helper   *string `json:"helper"`
	CanTake  bool    `json:"can_take"`
	CanClose bool    `json:"can_close"`
	Comments int     `json:"comments"`
}

// Raise your hand (ADR 0039): a member raises a hand, the pool shows it to
// the project's team only, someone else takes it, the requester resolves it.
func TestHelpRequests(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	dev, devID := admin.invitee(box, "dev@acme.test", "member")
	mate, mateID := admin.invitee(box, "mate@acme.test", "member")
	outsider, _ := admin.invitee(box, "out@acme.test", "member")
	look, lookID := admin.invitee(box, "look@acme.test", "member")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)
	for id, role := range map[string]string{devID: "member", mateID: "member", lookID: "viewer"} {
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+id, map[string]string{"role": role}, nil)
	}
	var it item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Hard one"}, &it)

	var er errResp
	if got := dev.do("POST", "/api/v1/work-items/"+it.ID+"/help-requests", map[string]any{"message": " "}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("empty message: %d", got)
	}
	if got := look.do("POST", "/api/v1/work-items/"+it.ID+"/help-requests", map[string]any{"message": "help"}, &er); got != http.StatusForbidden {
		t.Fatalf("viewer raises: %d", got)
	}
	var h helpResp
	dev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.ID+"/help-requests", map[string]any{"message": "Stuck on the API", "urgency": "blocker"}, &h)
	if h.Status != "open" || h.Urgency != "blocker" || h.CanTake || !h.CanClose {
		t.Fatalf("raised: %+v", h)
	}
	if got := dev.do("POST", "/api/v1/work-items/"+it.ID+"/help-requests", map[string]any{"message": "again"}, &er); got != http.StatusConflict {
		t.Fatalf("second open request: %d", got)
	}

	// The project manager (admin is tenant-wide, so check the notification on watchers instead) and the team see it.
	var pool struct{ Items []helpResp }
	mate.must(http.StatusOK, "GET", "/api/v1/help-requests", nil, &pool)
	if len(pool.Items) != 1 || !pool.Items[0].CanTake || pool.Items[0].CanClose {
		t.Fatalf("mate pool: %+v", pool.Items)
	}
	look.must(http.StatusOK, "GET", "/api/v1/help-requests", nil, &pool)
	if len(pool.Items) != 1 || pool.Items[0].CanTake {
		t.Fatalf("viewer pool: %+v", pool.Items)
	}
	outsider.must(http.StatusOK, "GET", "/api/v1/help-requests", nil, &pool)
	if len(pool.Items) != 0 {
		t.Fatalf("outsider sees pool: %+v", pool.Items)
	}
	if got := outsider.do("POST", "/api/v1/help-requests/"+h.ID+"/take", map[string]any{}, &er); got != http.StatusNotFound {
		t.Fatalf("outsider takes: %d", got)
	}
	var count struct{ Active int }
	mate.must(http.StatusOK, "GET", "/api/v1/help-requests/count", nil, &count)
	if count.Active != 1 {
		t.Fatalf("count: %+v", count)
	}

	if got := dev.do("POST", "/api/v1/help-requests/"+h.ID+"/take", map[string]any{}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("own take: %d", got)
	}
	mate.must(http.StatusOK, "POST", "/api/v1/help-requests/"+h.ID+"/take", map[string]any{}, &h)
	if h.Status != "in_progress" || h.Helper == nil || !h.CanClose {
		t.Fatalf("taken: %+v", h)
	}
	var notes struct {
		Items []struct{ Kind string }
	}
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &notes)
	if len(notes.Items) == 0 || notes.Items[0].Kind != "help_taken" {
		t.Fatalf("requester notes: %+v", notes.Items)
	}

	// Comments (ADR 0049): the team talks on the request, outsiders do not see it.
	type comment struct {
		ID       string  `json:"id"`
		Author   string  `json:"author"`
		Body     string  `json:"body"`
		EditedAt *string `json:"edited_at"`
	}
	var c comment
	cs := "/api/v1/help-requests/" + h.ID + "/comments"
	mate.must(http.StatusCreated, "POST", cs, map[string]any{"body": " Which endpoint? "}, &c)
	if c.Body != "Which endpoint?" || c.Author == "" {
		t.Fatalf("comment: %+v", c)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &notes)
	if notes.Items[0].Kind != "help_comment" {
		t.Fatalf("requester comment note: %+v", notes.Items)
	}
	look.must(http.StatusCreated, "POST", cs, map[string]any{"body": "Ask @mate", "mentions": []string{mateID}}, nil)
	mate.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &notes)
	if notes.Items[0].Kind != "mention" || (len(notes.Items) > 1 && notes.Items[1].Kind == "help_comment") {
		t.Fatalf("mentioned helper gets one note: %+v", notes.Items)
	}
	for _, body := range []string{"", "  ", strings.Repeat("x", 5001)} {
		if got := dev.do("POST", cs, map[string]any{"body": body}, &er); got != http.StatusUnprocessableEntity {
			t.Fatalf("bad comment body: %d", got)
		}
	}
	if got := outsider.do("GET", cs, nil, &er); got != http.StatusNotFound {
		t.Fatalf("outsider reads comments: %d", got)
	}
	if got := outsider.do("POST", cs, map[string]any{"body": "hi"}, &er); got != http.StatusNotFound {
		t.Fatalf("outsider comments: %d", got)
	}
	if got := dev.do("PATCH", "/api/v1/help-comments/"+c.ID, map[string]any{"body": "x"}, &er); got != http.StatusForbidden {
		t.Fatalf("edit another's comment: %d", got)
	}
	if got := dev.do("DELETE", "/api/v1/help-comments/"+c.ID, nil, &er); got != http.StatusForbidden {
		t.Fatalf("delete another's comment: %d", got)
	}
	mate.must(http.StatusOK, "PATCH", "/api/v1/help-comments/"+c.ID, map[string]any{"body": "Which endpoint exactly?"}, &c)
	if c.EditedAt == nil {
		t.Fatalf("edited: %+v", c)
	}
	var list struct{ Items []comment }
	dev.must(http.StatusOK, "GET", cs, nil, &list)
	if len(list.Items) != 2 || list.Items[0].Body != "Which endpoint exactly?" {
		t.Fatalf("comments: %+v", list.Items)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/help-comments/"+c.ID, nil, nil)
	mate.must(http.StatusOK, "GET", "/api/v1/help-requests", nil, &pool)
	if pool.Items[0].Comments != 1 {
		t.Fatalf("comment count: %+v", pool.Items)
	}

	dev.must(http.StatusOK, "POST", "/api/v1/help-requests/"+h.ID+"/resolve", map[string]any{"resolution": "Paired, fixed"}, &h)
	if h.Status != "resolved" || h.CanClose || h.CanTake {
		t.Fatalf("resolved: %+v", h)
	}
	if got := mate.do("POST", "/api/v1/help-requests/"+h.ID+"/cancel", map[string]any{}, &er); got != http.StatusConflict {
		t.Fatalf("close twice: %d", got)
	}
	mate.must(http.StatusOK, "GET", "/api/v1/help-requests", nil, &pool)
	if len(pool.Items) != 0 {
		t.Fatalf("active pool after resolve: %+v", pool.Items)
	}
	mate.must(http.StatusOK, "GET", "/api/v1/help-requests?status=closed", nil, &pool)
	if len(pool.Items) != 1 {
		t.Fatalf("closed pool: %+v", pool.Items)
	}
	mate.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &notes)
	if len(notes.Items) == 0 || notes.Items[0].Kind != "help_resolved" {
		t.Fatalf("helper notes: %+v", notes.Items)
	}

	// A new hand after the old one closed is fine; the requester can withdraw it.
	dev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.ID+"/help-requests", map[string]any{"message": "One more"}, &h)
	dev.must(http.StatusOK, "POST", "/api/v1/help-requests/"+h.ID+"/cancel", map[string]any{}, &h)
	if h.Status != "cancelled" {
		t.Fatalf("cancelled: %+v", h)
	}

	// Status report lists the project with its counters.
	var rep struct {
		Projects []struct {
			Project  struct{ Key string }
			OpenHelp int `json:"open_help_requests"`
		}
	}
	admin.must(http.StatusOK, "GET", "/api/v1/reports/projects", nil, &rep)
	if len(rep.Projects) != 1 || rep.Projects[0].Project.Key != "HPM" || rep.Projects[0].OpenHelp != 0 {
		t.Fatalf("status report: %+v", rep)
	}
}
