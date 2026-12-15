package project

import "testing"

func TestPlaceCards(t *testing.T) {
	two := 2
	cols := []BoardColumn{
		{Status: "todo", Category: "todo"},
		{Status: "doing", Category: "in_progress", WIPLimit: &two},
		{Status: "done", Category: "done", WIPLimit: &two},
	}
	items := []BacklogItem{
		{ID: "a", Status: "doing"}, {ID: "b", Status: "doing"}, {ID: "c", Status: "doing"},
		{ID: "d", Status: "blocked"}, // no column: the first one
		{ID: "e", Status: "done"}, {ID: "f", Status: "done"}, {ID: "g", Status: "done"},
	}
	cards := placeCards(cols, items)
	if cards[3].Column != "todo" || cols[0].Count != 1 || cols[1].Count != 3 || !cols[1].OverWIP {
		t.Fatalf("columns: %+v cards: %+v", cols, cards)
	}
	if cols[2].OverWIP {
		t.Fatal("a done column is never over its WIP limit")
	}
}
