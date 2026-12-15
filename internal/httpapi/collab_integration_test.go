package httpapi

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

// upload posts a raw file body as the web client does.
func (c *client) upload(path, name, typ string, data []byte, contentType string) (int, []byte) {
	c.e.t.Helper()
	req, _ := http.NewRequest("POST", c.e.srv.URL+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-File-Name", name)
	req.Header.Set("X-File-Type", typ)
	res, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// Work item detail (FR-309, FR-311): comments with mentions, attachments,
// checklist and activity history.
func TestCollaboration(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x"}, nil)
	var it item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "story", "title": "Login"}, &it)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	viewer, viewerID := admin.invitee(box, "v@acme.test", "member")
	_, outID := admin.invitee(box, "o@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+viewerID, map[string]any{"role": "viewer"}, nil)

	// Comments: project viewers comment too; mentions must see the project.
	type comment struct {
		ID       string   `json:"id"`
		Body     string   `json:"body"`
		Author   string   `json:"author"`
		Mentions []string `json:"mentions"`
	}
	var c1, c2 comment
	dev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "Ready for review @v", "mentions": []string{viewerID, viewerID}}, &c1)
	if len(c1.Mentions) != 1 || c1.Mentions[0] != viewerID {
		t.Fatalf("comment: %+v", c1)
	}
	var er errResp
	if got := dev.do("POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "x", "mentions": []string{outID}}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "mentions" {
		t.Fatalf("mention outsider: %d %+v", got, er)
	}
	viewer.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/comments", map[string]any{"body": "Looks good"}, &c2)
	if got := dev.do("PATCH", "/api/v1/comments/"+c2.ID, map[string]any{"body": "hijack"}, nil); got != http.StatusForbidden {
		t.Fatalf("edit someone else's comment: %d", got)
	}
	dev.must(http.StatusOK, "PATCH", "/api/v1/comments/"+c1.ID, map[string]any{"body": "Ready"}, &c1)
	if got := dev.do("DELETE", "/api/v1/comments/"+c2.ID, nil, nil); got != http.StatusForbidden {
		t.Fatalf("member deletes other's comment: %d", got)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/comments/"+c2.ID, nil, nil)
	var cl struct{ Items []comment }
	viewer.must(http.StatusOK, "GET", "/api/v1/work-items/"+it.Key+"/comments", nil, &cl)
	if len(cl.Items) != 1 || cl.Items[0].Body != "Ready" {
		t.Fatalf("comments: %+v", cl.Items)
	}

	// Attachments: raw body upload; viewers cannot upload; download headers.
	path := "/api/v1/work-items/" + it.Key + "/attachments"
	if got, _ := dev.upload(path, "a.txt", "text/plain", []byte("hi"), "text/plain"); got != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain upload (CSRF-able type): %d", got)
	}
	if got, _ := viewer.upload(path, "a.txt", "text/plain", []byte("hi"), "application/octet-stream"); got != http.StatusForbidden {
		t.Fatalf("viewer uploads: %d", got)
	}
	got, raw := dev.upload(path, "..%2Fevil%22name.html", "text/html", []byte("<script>alert(1)</script>"), "application/octet-stream")
	if got != http.StatusCreated || !strings.Contains(string(raw), `"file_name":"evilname.html"`) {
		t.Fatalf("upload: %d %s", got, raw)
	}
	var list struct {
		Items []struct {
			ID        string `json:"id"`
			SizeBytes int64  `json:"size_bytes"`
		}
	}
	viewer.must(http.StatusOK, "GET", path, nil, &list)
	if len(list.Items) != 1 || list.Items[0].SizeBytes != 25 {
		t.Fatalf("attachments: %+v", list.Items)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/attachments/"+list.Items[0].ID, nil)
	res, err := viewer.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != "<script>alert(1)</script>" || res.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download: %d %v", res.StatusCode, res.Header)
	}
	big := make([]byte, 10<<20+1)
	if got, _ := dev.upload(path, "big.bin", "", big, "application/octet-stream"); got != http.StatusRequestEntityTooLarge {
		t.Fatalf("too big: %d", got)
	}
	dev.must(http.StatusNoContent, "DELETE", "/api/v1/attachments/"+list.Items[0].ID, nil, nil)
	if got := viewer.do("GET", "/api/v1/attachments/"+list.Items[0].ID, nil, nil); got != http.StatusNotFound {
		t.Fatalf("deleted attachment: %d", got)
	}

	// Checklist and acceptance criteria.
	var ck struct {
		ID   string `json:"id"`
		Done bool   `json:"done"`
	}
	dev.must(http.StatusCreated, "POST", "/api/v1/work-items/"+it.Key+"/checklist", map[string]any{"kind": "acceptance", "text": "User can sign in"}, &ck)
	dev.must(http.StatusOK, "PATCH", "/api/v1/checklist/"+ck.ID, map[string]any{"done": true}, &ck)
	if !ck.Done {
		t.Fatalf("checklist: %+v", ck)
	}
	if got := viewer.do("PATCH", "/api/v1/checklist/"+ck.ID, map[string]any{"done": false}, nil); got != http.StatusForbidden {
		t.Fatalf("viewer ticks: %d", got)
	}

	// Activity: the item's own changes and its comments, files, checklist.
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+it.Key, map[string]any{"status": "in_progress", "assignee_id": devID}, nil)
	var act struct {
		Items []struct {
			Entity  string `json:"entity"`
			Action  string `json:"action"`
			Actor   string `json:"actor"`
			Changes []struct {
				Field string `json:"field"`
			} `json:"changes"`
		}
	}
	viewer.must(http.StatusOK, "GET", "/api/v1/work-items/"+it.Key+"/activity", nil, &act)
	if len(act.Items) < 8 || act.Items[0].Entity != "work_item" || len(act.Items[0].Changes) != 2 ||
		act.Items[0].Changes[0].Field != "assignee" || act.Items[0].Changes[1].Field != "status" {
		t.Fatalf("activity: %+v", act.Items)
	}
	seen := map[string]bool{}
	for _, a := range act.Items {
		seen[a.Entity+":"+a.Action] = true
	}
	for _, k := range []string{"comment:create", "comment:delete", "attachment:create", "attachment:delete", "checklist_item:update", "work_item:create"} {
		if !seen[k] {
			t.Fatalf("activity misses %s: %+v", k, act.Items)
		}
	}
}
