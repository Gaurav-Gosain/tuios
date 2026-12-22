package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestGUIShortcutHandlers(t *testing.T) {
	cfg := config.DefaultConfig()
	a := &App{}
	a.tk.reg = config.NewKeybindRegistry(cfg)
	menu := a.buildMenu(&mygo.MenuItem{})
	file, err := parser.ParseFile(token.NewFileSet(), "actions.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	handled := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "run" {
			continue
		}
		for _, stmt := range fn.Body.List {
			sw, ok := stmt.(*ast.SwitchStmt)
			if !ok {
				continue
			}
			for _, stmt := range sw.Body.List {
				clause := stmt.(*ast.CaseClause)
				if len(clause.Body) == 0 {
					continue
				}
				for _, expr := range clause.List {
					if lit, ok := expr.(*ast.BasicLit); ok {
						id, err := strconv.Unquote(lit.Value)
						if err != nil {
							t.Fatal(err)
						}
						handled[guiAction(id)] = true
					}
				}
			}
		}
	}
	for action, keys := range cfg.Keybindings.GUI {
		if len(keys) == 0 {
			continue
		}
		item := menu.ItemByID(action)
		if item == nil || item.Accelerator == "" || item.Accelerator != acceleratorOf(keys[0]) {
			t.Errorf("%s (%v) has no accelerator", action, keys)
			continue
		}
		if item.Role == mygo.RoleCopy || item.Role == mygo.RolePaste {
			continue
		}
		if item.Click == nil || action != "gui_quit" && !handled[action] {
			t.Errorf("%s has no handler", action)
		}
	}
}
