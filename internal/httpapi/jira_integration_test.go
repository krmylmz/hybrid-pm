package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

const jiraCSV = "Summary,Issue key,Issue id,Issue Type,Status,Status Category,Priority,Assignee,Parent id,Custom field (Epic Link),Original Estimate,Custom field (Story Points),Due date,Labels,Inward issue link (Blocks)\n" +
	"Checkout,SHOP-1,10001,Epic,Backlog,To Do,High,,,,,,,web,\n" +
	"Pay by card,SHOP-2,10002,Story,In Progress,In Progress,Medium,d@acme.test,,SHOP-1,28800,5,15/Jan/27 12:00 AM,,SHOP-4\n" +
	"Wire API,SHOP-3,10003,Sub-task,Closed,Done,Lowest,Nobody Known,10002,,7200,,,,\n" +
	"Design review,SHOP-4,10004,Task,Waiting,,Urgent,,,SHOP-1,,,,,SHOP-99\n"

// Jira CSV (FR-1005): dry run, tree from Parent id / Epic Link, status by
// category, priority, assignee by e-mail, Blocks links, manager-only.
func TestJiraImport(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "SHOP", "name": "Shop"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/SHOP/members/"+devID, map[string]any{"role": "member"}, nil)

	type result struct {
		DryRun       bool     `json:"dry_run"`
		Items        int      `json:"items"`
		Dependencies int      `json:"dependencies"`
		Warnings     []string `json:"warnings"`
		Log          []struct {
			Code string `json:"code"`
		} `json:"log"`
	}
	var r result
	admin.must(http.StatusOK, "POST", "/api/v1/projects/SHOP/import/jira", map[string]any{"csv": jiraCSV, "dry_run": true}, &r)
	if !r.DryRun || r.Items != 4 || r.Dependencies != 1 {
		t.Fatalf("dry run: %+v", r)
	}
	var list struct{ Items []item }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/SHOP/work-items", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("dry run wrote %d items", len(list.Items))
	}
	if code := dev.do("POST", "/api/v1/projects/SHOP/import/jira", map[string]any{"csv": jiraCSV}, nil); code != http.StatusForbidden {
		t.Fatalf("member import: %d", code)
	}
	var er errResp
	if code := admin.do("POST", "/api/v1/projects/SHOP/import/jira", map[string]any{"csv": "a,b\n1,2\n"}, &er); code != http.StatusUnprocessableEntity || er.Error.Field != "csv" {
		t.Fatalf("bad csv: %d %+v", code, er)
	}

	admin.must(http.StatusCreated, "POST", "/api/v1/projects/SHOP/import/jira", map[string]any{"csv": jiraCSV}, &r)
	w := strings.Join(r.Warnings, "|")
	for _, want := range []string{"Nobody Known: no matching user or resource; 1 item(s) left unassigned", "status Waiting imported as Yapılacak", "priority Urgent", "SHOP-99 is not in the file"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q missing in %v", want, r.Warnings)
		}
	}
	codes := []string{}
	for _, n := range r.Log {
		codes = append(codes, n.Code)
	}
	if c := strings.Join(codes, ","); !strings.Contains(c, "person_skipped") || !strings.Contains(c, "columns_ignored") {
		t.Errorf("log codes: %s", c)
	}
	var tree struct {
		Items []struct {
			WBS           string   `json:"wbs"`
			Type          string   `json:"type"`
			Title         string   `json:"title"`
			Status        string   `json:"status"`
			Priority      int      `json:"priority"`
			AssigneeID    *string  `json:"assignee_id"`
			EstimateHours *float64 `json:"estimate_hours"`
			StoryPoints   *float64 `json:"story_points"`
			Deadline      *string  `json:"deadline"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/SHOP/work-items", nil, &tree)
	got := []string{}
	for _, it := range tree.Items {
		got = append(got, it.WBS+" "+it.Type+" "+it.Title+" "+it.Status)
	}
	if strings.Join(got, "|") != "1 epic Checkout todo|1.1 story Pay by card in_progress|1.1.1 subtask Wire API done|1.2 task Design review todo" {
		t.Fatalf("tree: %v", got)
	}
	s := tree.Items[1]
	if s.Priority != 3 || s.AssigneeID == nil || *s.AssigneeID != devID || s.EstimateHours == nil || *s.EstimateHours != 8 ||
		s.StoryPoints == nil || *s.StoryPoints != 5 || s.Deadline == nil || *s.Deadline != "2027-01-15" {
		t.Fatalf("story: %+v", s)
	}
	if tree.Items[0].Priority != 2 || tree.Items[2].Priority != 5 {
		t.Fatalf("priorities: %+v", tree.Items)
	}
	var deps struct {
		Items []struct {
			Type string `json:"type"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/SHOP/dependencies", nil, &deps)
	if len(deps.Items) != 1 || deps.Items[0].Type != "FS" {
		t.Fatalf("deps: %+v", deps)
	}
	// Imports do not notify: the assignee has no notification.
	var notes struct {
		Items []any `json:"items"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &notes)
	if len(notes.Items) != 0 {
		t.Fatalf("notifications: %+v", notes)
	}
}
