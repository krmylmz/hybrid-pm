package httpapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/auth"
)

// Every text of a server-made file has its English (labels.go).
func TestFileWordsTranslated(t *testing.T) {
	check := func(tr, where string) {
		if fileWords[tr] == "" {
			t.Errorf("%s: no English for %q in fileWords", where, tr)
		}
	}
	for _, m := range []map[string]string{activityLabel, dimHeader, tripStatusLabel, itemTypeLabel} {
		for k, v := range m {
			check(v, k)
		}
	}
	n := 0
	for _, file := range []string{"report.go", "trip.go"} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(x ast.Node) bool {
			c, ok := x.(*ast.CallExpr)
			if !ok {
				return true
			}
			s, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || s.Sel.Name != "t" && s.Sel.Name != "row" {
				return true
			}
			for _, a := range c.Args {
				if b, ok := a.(*ast.BasicLit); ok {
					v, _ := strconv.Unquote(b.Value)
					check(v, fset.Position(b.Pos()).String())
					n++
				}
			}
			return true
		})
	}
	if n < 40 {
		t.Errorf("the scan looks broken: %d texts", n)
	}
}

func TestAccountMailsFollowLocale(t *testing.T) {
	a := &api{publicURL: "https://pm.example.com"}
	for locale, want := range map[string]string{"tr": "Merhaba Ada", "en": "Hello Ada", "": "Merhaba Ada"} {
		u := auth.UserAdmin{User: auth.User{Email: "ada@example.com", DisplayName: "Ada", Locale: locale}}
		for _, m := range []string{
			a.passwordResetMail(auth.Recipient{Email: "ada@example.com", DisplayName: "Ada", Locale: locale}, "tok").Text,
			a.inviteMail(u, "Bob", "Acme", "tok").Text,
		} {
			if !strings.HasPrefix(m, want) || !strings.Contains(m, "https://pm.example.com/") {
				t.Errorf("locale %q: %q", locale, m)
			}
		}
	}
}
