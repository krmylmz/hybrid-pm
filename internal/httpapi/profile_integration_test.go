package httpapi

import (
	"net/http"
	"testing"
)

// Settings > Profile: PATCH /auth/me changes the display name, the
// language, or both; a blank name is refused.
func TestUpdateMeDisplayName(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.signup("acme")
	var me struct {
		User struct {
			DisplayName string `json:"display_name"`
			Locale      string `json:"locale"`
		}
	}
	c.must(http.StatusOK, "PATCH", "/api/v1/auth/me", map[string]any{"display_name": "  Rays Y. "}, &me)
	if me.User.DisplayName != "Rays Y." {
		t.Fatalf("name: %+v", me)
	}
	c.must(http.StatusOK, "PATCH", "/api/v1/auth/me", map[string]any{"locale": "en"}, &me)
	if me.User.DisplayName != "Rays Y." || me.User.Locale != "en" {
		t.Fatalf("locale only: %+v", me)
	}
	var er errResp
	if got := c.do("PATCH", "/api/v1/auth/me", map[string]any{"display_name": " "}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("blank name: %d", got)
	}
}
