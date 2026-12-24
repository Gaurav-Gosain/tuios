package session

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type codeGraph struct {
	uses     map[string]map[string]bool
	handlers map[string]string
}

func typeName(e ast.Expr) string {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	if p, ok := e.(*ast.ParenExpr); ok {
		return typeName(p.X)
	}
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func readCodeGraph(t *testing.T) codeGraph {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	g := codeGraph{uses: map[string]map[string]bool{}, handlers: map[string]string{}}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name, types := fn.Name.Name, map[string]string{}
			typed := func(fields *ast.FieldList) {
				if fields == nil {
					return
				}
				for _, field := range fields.List {
					for _, id := range field.Names {
						types[id.Name] = typeName(field.Type)
					}
				}
			}
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				name = typeName(fn.Recv.List[0].Type) + "." + name
				typed(fn.Recv)
			}
			typed(fn.Type.Params)
			uses := g.uses[name]
			if uses == nil {
				uses = map[string]bool{}
				g.uses[name] = uses
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					typed(n.Type.Params)
				case *ast.SelectorExpr:
					on := typeName(n.X)
					if known := types[on]; known != "" {
						on = known
					}
					uses[on+"."+n.Sel.Name] = true
				case *ast.Ident:
					uses[n.Name] = true
				case *ast.CompositeLit:
					verb, handler := "", ""
					for _, e := range n.Elts {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						switch key, _ := kv.Key.(*ast.Ident); {
						case key == nil:
						case key.Name == "name":
							if lit, ok := kv.Value.(*ast.BasicLit); ok {
								verb, _ = strconv.Unquote(lit.Value)
							}
						case key.Name == "handler":
							if sel, ok := kv.Value.(*ast.SelectorExpr); ok {
								handler = typeName(sel.X) + "." + sel.Sel.Name
							}
						}
					}
					if verb != "" && handler != "" {
						g.handlers[verb] = handler
					}
				}
				return true
			})
		}
	}
	return g
}

func (g codeGraph) reaches(from string, to ...string) []string {
	seen, queue := map[string]string{from: ""}, []string{from}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if slices.Contains(to, at) {
			var path []string
			for ; at != ""; at = seen[at] {
				path = append([]string{at}, path...)
			}
			return path
		}
		for _, next := range slices.Sorted(maps.Keys(g.uses[at])) {
			if _, old := seen[next]; !old && g.uses[next] != nil || !old && slices.Contains(to, next) {
				seen[next] = at
				queue = append(queue, next)
			}
		}
	}
	return nil
}
