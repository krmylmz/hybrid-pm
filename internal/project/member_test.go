package project

import "testing"

func TestAccessFor(t *testing.T) {
	for _, c := range []struct {
		system, project string
		want            Access
	}{
		{"admin", "", AccessManage},
		{"pmo", "viewer", AccessManage},
		{"pm", "", AccessNone},
		{"pm", "pm", AccessManage},
		{"member", "pm", AccessManage},
		{"member", "member", AccessWrite},
		{"pm", "viewer", AccessRead},
		{"viewer", "pm", AccessRead},
		{"guest", "member", AccessRead},
		{"guest", "", AccessNone},
		{"member", "bogus", AccessNone},
	} {
		if got := accessFor(c.system, c.project); got != c.want {
			t.Errorf("accessFor(%q, %q) = %v, want %v", c.system, c.project, got, c.want)
		}
	}
}
