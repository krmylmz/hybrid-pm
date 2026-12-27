package project

import "testing"

// Both languages word the same notification kinds.
func TestMailLabelsBothLanguages(t *testing.T) {
	for _, p := range [][2]string{{"tr", "en"}, {"en", "tr"}} {
		for k := range mailLabels[p[0]] {
			if mailLabels[p[1]][k] == "" {
				t.Errorf("mail label %q has %s but no %s", k, p[0], p[1])
			}
		}
	}
}
