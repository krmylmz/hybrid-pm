// Package servertext finds the English messages the server can send to a
// person (errors and warnings) in the Go source, so that a test can demand a
// Turkish text for each one in web/src/i18n/server.json.
package servertext

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Message is one text; the parts only known at run time are {1}, {2}, …
type Message struct {
	Text string
	Pos  string
}

// Field is an input name that a validation error can carry.
type Field struct{ Name, Pos string }

// msgArg is which argument of a call is the message shown to the person.
var msgArg = map[string]int{
	"apperr.Invalid":   1,
	"apperr.NotFound":  0,
	"apperr.Conflict":  1,
	"apperr.Forbidden": 0,
	"writeError":       3,
	// Local helpers that pass the text on.
	"bad":               1,
	"requireTenantWide": 1,
}

var (
	verb = regexp.MustCompile(`%(?:%|[-+# 0]*[0-9]*(?:\.[0-9]+)?[a-zA-Z])`)
	// Names that hold warnings: x.Warnings, warn, costWarnings, extWarn…
	warnName = regexp.MustCompile(`(?i)warn(ing)?s?$`)
	letters  = regexp.MustCompile(`[A-Za-z]{2}`)
	holes    = regexp.MustCompile(`\x00`)
	fieldRe  = regexp.MustCompile(`^[a-z][a-z_]*$`)
	// Trigger errors that reach the client as they are (see mapDBError).
	raise = regexp.MustCompile(`RAISE EXCEPTION '([^']+)'[^;]*ERRCODE = 'HP`)
)

// Triggers finds the client-facing trigger errors in SQL migrations.
func Triggers(files fs.FS) ([]Message, error) {
	var out []Message
	err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".sql") {
			return err
		}
		b, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		for _, m := range raise.FindAllStringSubmatch(string(b), -1) {
			out = append(out, Message{Text: number(strings.ReplaceAll(m[1], "%", "\x00")), Pos: path})
		}
		return nil
	})
	return out, err
}

// Scan reads the non-test Go files under dir.
func Scan(dir string) ([]Message, []Field, error) {
	var out []Message
	var fields []Field
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		add := func(e ast.Expr, prefix, suffix string) {
			t := prefix + template(e) + suffix
			if letters.MatchString(strings.TrimSuffix(t, suffix)) {
				out = append(out, Message{Text: number(t), Pos: fset.Position(e.Pos()).String()})
			}
		}
		// Texts built elsewhere are marked with a "//servertext" comment on
		// the same line; every string on that line counts.
		marked := map[int]bool{}
		for _, g := range f.Comments {
			for _, c := range g.List {
				if strings.HasPrefix(c.Text, "//servertext") {
					marked[fset.Position(c.Pos()).Line] = true
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok && marked[fset.Position(n.Pos()).Line] && isText(e) {
				add(e, "", "")
				return false
			}
			switch x := n.(type) {
			case *ast.CallExpr:
				name := callName(x)
				if i, ok := msgArg[name]; ok && len(x.Args) > i {
					suffix := ""
					if name == "apperr.NotFound" {
						suffix = " not found"
					}
					add(x.Args[i], "", suffix)
				}
				if (name == "apperr.Invalid" || name == "bad") && len(x.Args) > 0 {
					// "costs", or the last part of field+".percent".
					t := template(x.Args[0])
					if f := t[strings.LastIndexAny(t, ".\x00")+1:]; fieldRe.MatchString(f) {
						fields = append(fields, Field{Name: f, Pos: fset.Position(x.Pos()).String()})
					}
				}
				if name == "append" && len(x.Args) > 1 && warnName.MatchString(lastName(x.Args[0])) {
					for _, a := range x.Args[1:] {
						if _, ok := a.(*ast.Ident); !ok {
							add(a, "", "")
						}
					}
				}
			}
			return true
		})
		return nil
	})
	return out, fields, err
}

func isText(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.BinaryExpr:
		return x.Op == token.ADD && letters.MatchString(template(x))
	case *ast.CallExpr:
		return callName(x) == "fmt.Sprintf" || callName(x) == "fmt.Errorf"
	}
	return false
}

// template writes e with a NUL for every part that is not a literal.
func template(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return template(x.X)
	case *ast.BasicLit:
		if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
			return verb.ReplaceAllStringFunc(s, func(v string) string {
				switch v[len(v)-1] {
				case '%':
					return "%"
				case 'q':
					return "\"\x00\""
				}
				return "\x00"
			})
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return template(x.X) + template(x.Y)
		}
	case *ast.CallExpr:
		if n := callName(x); (n == "fmt.Sprintf" || n == "fmt.Errorf") && len(x.Args) > 0 {
			return template(x.Args[0])
		}
	}
	return "\x00"
}

func number(s string) string {
	i := 0
	return holes.ReplaceAllStringFunc(s, func(string) string {
		i++
		return "{" + strconv.Itoa(i) + "}"
	})
}

func callName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if p, ok := f.X.(*ast.Ident); ok {
			return p.Name + "." + f.Sel.Name
		}
		return f.Sel.Name
	}
	return ""
}

func lastName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.IndexExpr:
		return lastName(x.X)
	}
	return ""
}
