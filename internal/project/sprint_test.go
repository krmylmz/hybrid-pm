package project

import (
	"slices"
	"testing"
)

func TestReorder(t *testing.T) {
	cur := []string{"a", "b", "c", "d"}
	for _, c := range []struct {
		moved  []string
		before string
		want   []string
	}{
		{[]string{"d"}, "a", []string{"d", "a", "b", "c"}},
		{[]string{"a"}, "", []string{"b", "c", "d", "a"}},
		{[]string{"c", "a"}, "b", []string{"c", "a", "b", "d"}},
		{[]string{"b"}, "c", []string{"a", "b", "c", "d"}},
		{[]string{"x"}, "", []string{"a", "b", "c", "d", "x"}},
	} {
		if got := reorder(cur, c.moved, c.before); !slices.Equal(got, c.want) {
			t.Errorf("reorder(%v before %q) = %v, want %v", c.moved, c.before, got, c.want)
		}
	}
}
