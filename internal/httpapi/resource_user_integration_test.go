package httpapi

import (
	"net/http"
	"testing"
)

// Users and resources are linked (pilot feedback): a resource can be tied to
// a user later, the team list shows each member's resource and role, and a
// user has at most one resource.
func TestResourceUserLink(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)
	_, aliID := admin.invitee(box, "ali@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+aliID, map[string]any{"role": "member"}, nil)

	type res struct {
		ID        string  `json:"id"`
		UserID    *string `json:"user_id"`
		Generic   bool    `json:"generic"`
		UserName  *string `json:"user_name"`
		UserEmail *string `json:"user_email"`
	}
	var dev, other res
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Senior developer", "role_name": "Developer"}, &dev)
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Other"}, &other)
	if !dev.Generic || dev.UserID != nil {
		t.Fatalf("generic: %+v", dev)
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/resources/"+dev.ID, map[string]any{"user_id": aliID}, &dev)
	if dev.Generic || dev.UserID == nil || *dev.UserID != aliID || dev.UserEmail == nil || *dev.UserEmail != "ali@acme.test" {
		t.Fatalf("linked: %+v", dev)
	}
	var er errResp
	if got := admin.do("PATCH", "/api/v1/resources/"+other.ID, map[string]any{"user_id": aliID}, &er); got != http.StatusConflict || er.Error.Code != "resource_user_taken" {
		t.Fatalf("second resource for the same user: %d %+v", got, er)
	}
	var members struct {
		Items []struct {
			UserID       string  `json:"user_id"`
			ResourceID   *string `json:"resource_id"`
			ResourceRole *string `json:"resource_role"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/members", nil, &members)
	found := false
	for _, m := range members.Items {
		if m.UserID == aliID {
			found = m.ResourceID != nil && *m.ResourceID == dev.ID && m.ResourceRole != nil && *m.ResourceRole == "Developer"
		}
	}
	if !found {
		t.Fatalf("member resource: %+v", members)
	}
	// Unlinking makes it generic again; then the other resource can take the user.
	admin.must(http.StatusOK, "PATCH", "/api/v1/resources/"+dev.ID, map[string]any{"user_id": nil}, &dev)
	if !dev.Generic || dev.UserID != nil || dev.UserName != nil {
		t.Fatalf("unlinked: %+v", dev)
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/resources/"+other.ID, map[string]any{"user_id": aliID}, nil)
}
