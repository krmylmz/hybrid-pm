package project

import (
	"strings"
	"testing"
)

// Titles are limited to 500 characters, as the database counts them, not
// 500 bytes: imports cut at 500 runes and Turkish letters are two bytes.
func TestValidateTitleCountsCharacters(t *testing.T) {
	for _, tc := range []struct {
		title string
		ok    bool
	}{
		{strings.Repeat("ş", 500), true},
		{strings.Repeat("ş", 501), false},
		{strings.Repeat("x", 500), true},
		{"  ", false},
	} {
		if _, err := validateTitle(tc.title); (err == nil) != tc.ok {
			t.Errorf("validateTitle(%d runes): err = %v, want ok = %v", len([]rune(tc.title)), err, tc.ok)
		}
	}
}
