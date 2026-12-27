package servertext

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/perm"
)

const (
	src  = "../../web/src/"
	dict = src + "i18n/server.json"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// texts of one entry: "Turkish" or ["Turkish", "English"].
func texts(t *testing.T, key string, raw json.RawMessage) []string {
	t.Helper()
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var two []string
	if err := json.Unmarshal(raw, &two); err != nil || len(two) != 2 {
		t.Errorf("%q must be a text or [Turkish, English]", key)
	}
	return two
}

var hole = regexp.MustCompile(`\{[*@]?(\d+)\}`)

func holesOf(s string) string {
	var out []string
	for _, m := range hole.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ",")
}

// Every error and warning the server can send, and every input name an error
// can carry, has its Turkish text in web/src/i18n/server.json.
func TestServerTextsTranslated(t *testing.T) {
	var d struct{ Fields, Messages map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(read(t, dict)), &d); err != nil {
		t.Fatal(err)
	}
	msgs, fields, err := Scan("..")
	if err != nil {
		t.Fatal(err)
	}
	trig, err := Triggers(os.DirFS("../../migrations"))
	if err != nil {
		t.Fatal(err)
	}
	msgs = append(msgs, trig...)
	if len(msgs) < 300 || len(fields) < 100 || len(trig) == 0 {
		t.Fatalf("the scan looks broken: %d messages, %d fields, %d trigger errors", len(msgs), len(fields), len(trig))
	}
	used := map[string]bool{}
	for _, m := range msgs {
		if _, ok := d.Messages[m.Text]; !ok && !used[m.Text] {
			t.Errorf("%s: no Turkish text for %q in %s", m.Pos, m.Text, dict)
		}
		used[m.Text] = true
	}
	for _, f := range fields {
		if _, ok := d.Fields[f.Name]; !ok {
			t.Errorf("%s: no label for the field %q in %s", f.Pos, f.Name, dict)
		}
	}
	for k, raw := range d.Messages {
		if !used[k] {
			t.Errorf("%s: nothing sends %q any more", dict, k)
		}
		for _, v := range texts(t, k, raw) {
			if v == "" || holesOf(v) != holesOf(k) {
				t.Errorf("%s: placeholders differ: %q vs %q", dict, k, v)
			}
		}
	}
	for k, raw := range d.Fields {
		texts(t, k, raw)
	}
}

// Codes that the web client words itself must be known there.
func TestCodesWorded(t *testing.T) {
	importText := read(t, src+"importText.ts")
	for _, dir := range []string{"../project", "../jira", "../msproject"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			for _, m := range regexp.MustCompile(`importlog\.(?:Warn|Inform)\("(\w+)"`).FindAllStringSubmatch(read(t, dir+"/"+e.Name()), -1) {
				if !strings.Contains(importText, "case '"+m[1]+"'") || !strings.Contains(importText, " "+m[1]+": t(") {
					t.Errorf("import note %q has no sentence or group title in importText.ts", m[1])
				}
			}
		}
	}
	roles := read(t, src+"Roles.tsx")
	for _, k := range perm.All() {
		if !strings.Contains(roles, "'"+string(k)+"'") {
			t.Errorf("permission %q has no label in Roles.tsx", k)
		}
	}
}
