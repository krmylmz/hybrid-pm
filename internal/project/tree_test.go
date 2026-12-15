package project

import (
	"encoding/json"
	"testing"
)

func TestTreeOrderAndWBS(t *testing.T) {
	ptr := func(s string) *string { return &s }
	items := []WorkItem{
		{ID: "c", ParentID: ptr("a"), SortOrder: 2, seq: 3},
		{ID: "a", SortOrder: 1, seq: 1},
		{ID: "b", ParentID: ptr("a"), SortOrder: 1, seq: 2},
		{ID: "d", SortOrder: 2, seq: 4},
		{ID: "e", ParentID: ptr("b"), SortOrder: 1, seq: 5},
		{ID: "f", SortOrder: 2, seq: 6}, // ties on sort_order fall back to seq
	}
	got := treeOrder(items)
	want := []struct{ id, wbs string }{
		{"a", "1"}, {"b", "1.1"}, {"e", "1.1.1"}, {"c", "1.2"}, {"d", "2"}, {"f", "3"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d items, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].ID != w.id || got[i].WBS != w.wbs {
			t.Errorf("#%d: got %s %s, want %s %s", i, got[i].ID, got[i].WBS, w.id, w.wbs)
		}
	}
}

func TestOptUnmarshal(t *testing.T) {
	var p WorkItemPatch
	if err := jsonUnmarshal(`{"title":"x","description":null}`, &p); err != nil {
		t.Fatal(err)
	}
	if !p.Title.Set || !p.Title.Valid || p.Title.V != "x" {
		t.Errorf("title: %+v", p.Title)
	}
	if !p.Description.Set || p.Description.Valid {
		t.Errorf("description should be set to null: %+v", p.Description)
	}
	if p.Status.Set {
		t.Errorf("status should be absent: %+v", p.Status)
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
