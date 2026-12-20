package project

import (
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// presetActor is an actor holding one of the preset roles.
func presetActor(key string) Actor {
	for _, r := range perm.Presets {
		if r.Key == key {
			return Actor{Role: key, Perms: perm.Of(r.Permissions)}
		}
	}
	return Actor{Role: key}
}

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
		if got := accessFor(presetActor(c.system), c.project); got != c.want {
			t.Errorf("accessFor(%q, %q) = %v, want %v", c.system, c.project, got, c.want)
		}
	}
}
