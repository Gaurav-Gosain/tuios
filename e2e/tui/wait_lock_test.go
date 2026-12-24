package tuie2e

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// TestWaitConditionsReadOnlyTheirScreen fails when the condition of a WaitFor
// or a WaitForDesc uses the terminal that waits. The wait holds the lock of
// that terminal, so the condition stops on the lock and the time limit of the
// wait never ends it. Read the Screen that the condition receives.
//
// hostWrote takes the terminal only as a key and does not take its lock.
//
// Negative control: with awakeCup(term) in the condition of hoverCup, this
// names keep_awake_dock_test.go.
func TestWaitConditionsReadOnlyTheirScreen(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test files here: %v", err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			term, cond := waitCondition(n)
			if cond == nil {
				return true
			}
			checked++
			ast.Inspect(cond.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "hostWrote" {
						return false
					}
				}
				if id, ok := n.(*ast.Ident); ok && id.Name == term {
					t.Errorf("%s: the condition uses %s, which holds its lock while it waits: read the Screen the condition receives", fset.Position(id.Pos()), term)
				}
				return true
			})
			return true
		})
	}
	if checked < 100 {
		t.Errorf("only %d conditions were read, so this check no longer finds them", checked)
	}
}

func waitCondition(n ast.Node) (term string, cond *ast.FuncLit) {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return "", nil
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "WaitFor" && sel.Sel.Name != "WaitForDesc") {
		return "", nil
	}
	recv, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", nil
	}
	for _, arg := range call.Args {
		if lit, ok := arg.(*ast.FuncLit); ok {
			return recv.Name, lit
		}
	}
	return "", nil
}
