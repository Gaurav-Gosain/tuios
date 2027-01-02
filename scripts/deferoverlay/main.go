// Command deferoverlay shares deferred calls, formatted output and JSON object construction in release builds.
// It keeps the original source paths and line numbers for stack traces.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	root, err := os.Getwd()
	if err == nil {
		_, err = generate(root, filepath.Join(root, ".dev", "overlay"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(root, out string) (string, error) {
	replace := make(map[string]string)
	structCache := make(map[string]*pkgAppendInfo)
	visit := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		dst, err := rewrite(path, src)
		if err == nil {
			dst, err = rewriteCalls(path, dst)
		}
		if err == nil {
			dst, err = rewritePrint(rel, dst)
		}
		if err == nil {
			dst, err = rewriteFmt(rel, dst)
		}
		if err == nil {
			dst, err = rewriteObjects(rel, dst)
		}
		if err == nil {
			dst, err = rewriteAppend(root, rel, dst, structCache)
		}
		if err != nil || bytes.Equal(dst, src) {
			return err
		}
		replace[path] = filepath.Join(out, rel+".src")
		return write(replace[path], dst)
	}
	for _, dir := range []string{"cmd/tuios", "internal", "pkg", "trp", "vt", "loom", "sketch", "ui", "harness", "shot", "skills", "glint", "plot"} {
		p := filepath.Join(root, dir)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			continue
		}
		if err := filepath.WalkDir(p, visit); err != nil {
			return "", err
		}
	}
	data, err := json.Marshal(struct{ Replace map[string]string }{replace})
	if err != nil {
		return "", err
	}
	path := filepath.Join(out, "overlay.json")
	return path, write(path, data)
}

func write(path string, data []byte) error {
	if prev, err := os.ReadFile(path); err == nil && bytes.Equal(prev, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".overlay-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func deferredFuncLitSelector(call *ast.CallExpr) (*ast.SelectorExpr, bool) {
	fl, ok := call.Fun.(*ast.FuncLit)
	if !ok || len(call.Args) != 0 || fl.Body == nil || len(fl.Body.List) != 1 {
		return nil, false
	}
	if fl.Type.Params != nil && len(fl.Type.Params.List) != 0 {
		return nil, false
	}
	if fl.Type.Results != nil && len(fl.Type.Results.List) != 0 {
		return nil, false
	}
	var inner *ast.CallExpr
	switch stmt := fl.Body.List[0].(type) {
	case *ast.AssignStmt:
		if stmt.Tok != token.ASSIGN || len(stmt.Lhs) != 1 || len(stmt.Rhs) != 1 {
			return nil, false
		}
		if id, ok := stmt.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
			return nil, false
		}
		inner, ok = stmt.Rhs[0].(*ast.CallExpr)
		if !ok {
			return nil, false
		}
	case *ast.ExprStmt:
		inner, ok = stmt.X.(*ast.CallExpr)
		if !ok {
			return nil, false
		}
	default:
		return nil, false
	}
	if len(inner.Args) != 0 {
		return nil, false
	}
	sel, ok := inner.Fun.(*ast.SelectorExpr)
	return sel, ok
}

func rewrite(path string, src []byte) ([]byte, error) {
	if !bytes.Contains(src, []byte("defer ")) {
		return src, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) {
		return src, err
	}
	var buf bytes.Buffer
	last := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		locks := 0
		closes := 0
		others := 0
		var used map[string]bool
		var defs map[string]int
		var mutated map[string]bool
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.ForStmt, *ast.RangeStmt, *ast.LabeledStmt:
				return false
			case *ast.DeferStmt:
				var sel *ast.SelectorExpr
				fromLit := false
				if direct, ok := s.Call.Fun.(*ast.SelectorExpr); ok && len(s.Call.Args) == 0 {
					sel = direct
				} else if litSel, ok := deferredFuncLitSelector(s.Call); ok {
					sel = litSel
					fromLit = true
				} else {
					return true
				}
				id, method := selector(sel)
				name := "unlock"
				kind := 0
				switch sel.Sel.Name {
				case "Unlock", "RUnlock", "UnlockIO", "RUnlockIO":
					if locks != 0 {
						name = fmt.Sprintf("unlock%d", locks+1)
					}
					kind = 1
				case "Stop":
					name = "stop_" + id
					kind = 2
				case "Close", "close":
					name = fmt.Sprintf("close_%d", closes+1)
					kind = 3
				case "Done", "Recover", "leave", "remove", "cockpitTouch", "reviewMoved", "bump":
					name = fmt.Sprintf("defer_%d", others+1)
					kind = 4
				default:
					return true
				}
				if used == nil {
					used, defs, mutated = names(fn)
				}
				if id == "" || used == nil || defs[id] > 1 || used[name] {
					return true
				}
				if fromLit && mutated[id] {
					return true
				}
				start, end := fs.File(s.Pos()).Offset(s.Pos()), fs.File(s.End()).Offset(s.End())
				raw := string(src[start:end])
				if fromLit {
					switch raw {
					case "defer func() { _ = " + method + "() }()":
						name = "lit_" + name
					case "defer func() { " + method + "() }()":
						name = "call_" + name
					default:
						return true
					}
					if used[name] {
						return true
					}
				} else if raw != "defer "+method+"()" {
					return true
				}
				switch kind {
				case 1:
					locks++
				case 3:
					closes++
				case 4:
					others++
				}
				used[name] = true
				buf.Write(src[last:start])
				fmt.Fprintf(&buf, "%s := %s; defer %s()", name, method, name)
				last = end
			}
			return true
		})
	}
	if last == 0 {
		return src, nil
	}
	buf.Write(src[last:])
	return buf.Bytes(), nil
}

func selector(e ast.Expr) (root, text string) {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name, x.Name
	case *ast.SelectorExpr:
		root, text = selector(x.X)
		return root, text + "." + x.Sel.Name
	}
	return "", ""
}

func rootIdent(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return rootIdent(x.X)
	}
	return ""
}

func exprNames(fn *ast.FuncDecl) (map[string]bool, map[string]int) {
	used := make(map[string]bool)
	defs := make(map[string]int)
	declare := func(x ast.Expr) {
		if id, ok := x.(*ast.Ident); ok {
			defs[id.Name]++
		}
	}
	for n := range ast.Preorder(fn) {
		switch s := n.(type) {
		case *ast.Ident:
			used[s.Name] = true
		case *ast.Field:
			for _, id := range s.Names {
				declare(id)
			}
		case *ast.TypeSpec:
			declare(s.Name)
		case *ast.ValueSpec:
			for _, id := range s.Names {
				declare(id)
			}
		case *ast.AssignStmt:
			if s.Tok == token.DEFINE {
				for _, x := range s.Lhs {
					declare(x)
				}
			}
		case *ast.RangeStmt:
			if s.Tok == token.DEFINE {
				declare(s.Key)
				declare(s.Value)
			}
		}
	}
	return used, defs
}

func names(fn *ast.FuncDecl) (map[string]bool, map[string]int, map[string]bool) {
	used := make(map[string]bool)
	defs := make(map[string]int)
	mutated := make(map[string]bool)
	declare := func(x ast.Expr) {
		if id, ok := x.(*ast.Ident); ok {
			defs[id.Name]++
		}
	}
	for n := range ast.Preorder(fn) {
		switch s := n.(type) {
		case *ast.Ident:
			used[s.Name] = true
		case *ast.Field:
			for _, id := range s.Names {
				declare(id)
			}
		case *ast.TypeSpec:
			declare(s.Name)
		case *ast.ValueSpec:
			for _, id := range s.Names {
				declare(id)
			}
		case *ast.AssignStmt:
			if s.Tok == token.DEFINE {
				for _, x := range s.Lhs {
					declare(x)
				}
			} else {
				for _, x := range s.Lhs {
					if r := rootIdent(x); r != "" {
						mutated[r] = true
					}
				}
			}
		case *ast.IncDecStmt:
			if r := rootIdent(s.X); r != "" {
				mutated[r] = true
			}
		case *ast.UnaryExpr:
			if s.Op == token.AND {
				if r := rootIdent(s.X); r != "" {
					mutated[r] = true
				}
			}
		case *ast.RangeStmt:
			if s.Tok == token.DEFINE {
				declare(s.Key)
				declare(s.Value)
			} else {
				if r := rootIdent(s.Key); r != "" {
					mutated[r] = true
				}
				if r := rootIdent(s.Value); r != "" {
					mutated[r] = true
				}
			}
		case *ast.BranchStmt:
			if s.Tok == token.GOTO {
				return nil, nil, nil
			}
		}
	}
	return used, defs, mutated
}
