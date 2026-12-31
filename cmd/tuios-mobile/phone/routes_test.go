package phone

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryRouteHasAPage: a kind of page that the code names has its page in
// App.page, so that no button leads to a page that is not there yet.
func TestEveryRouteHasAPage(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	set := token.NewFileSet()
	used, pages, kinds := map[string]token.Pos{}, map[string]bool{}, map[string]bool{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if in, err := build.Default.MatchFile(".", name); err != nil || !in {
			continue
		}
		f, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, sp := range g.Specs {
					for _, id := range sp.(*ast.ValueSpec).Names {
						kinds[id.Name] = strings.HasPrefix(id.Name, "route")
					}
				}
				continue
			}
			fn, _ := d.(*ast.FuncDecl)
			ast.Inspect(d, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CaseClause:
					if fn != nil && fn.Recv != nil && fn.Name.Name == "page" {
						for _, e := range n.List {
							if id, ok := e.(*ast.Ident); ok {
								pages[id.Name] = true
							}
						}
					}
				case *ast.Ident:
					used[n.Name] = n.Pos()
				case *ast.BasicLit:
					if n.Kind == token.STRING && strings.Contains(strings.ToLower(n.Value), "in this build") {
						t.Errorf("%s: a text speaks of a page that is not done: %s", set.Position(n.Pos()), n.Value)
					}
				}
				return true
			})
		}
	}
	if len(pages) < 10 {
		t.Fatalf("found %d pages, the test reads the wrong place", len(pages))
	}
	for name, at := range used {
		if kinds[name] && !pages[name] {
			t.Errorf("%s: %s has no page in App.page: take the way to it out until the page is there", set.Position(at), name)
		}
	}
}
