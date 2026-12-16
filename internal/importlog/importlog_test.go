package importlog

import "testing"

func TestWarn(t *testing.T) {
	n := Warn("link_missing", "ABC-1", "issue {key} is not in the file", "key", "ABC-9")
	if n.Level != Warning || n.Code != "link_missing" || n.Args["key"] != "ABC-9" || n.Message != "ABC-1: issue ABC-9 is not in the file" {
		t.Fatalf("%+v", n)
	}
	if m := Inform("x", "", "plain"); m.Level != Info || m.Message != "plain" || m.Args != nil {
		t.Fatalf("%+v", m)
	}
}
