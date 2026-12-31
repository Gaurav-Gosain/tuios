// Command deferoverlay lets release builds share deferred method wrappers.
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
	visit := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dst, err := rewrite(path, src)
		if err != nil || bytes.Equal(dst, src) {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		replace[path] = filepath.Join(out, rel)
		return write(replace[path], dst)
	}
	for _, dir := range []string{"cmd/tuios", "internal", "pkg"} {
		if err := filepath.WalkDir(filepath.Join(root, dir), visit); err != nil {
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

// Concurrent builds may read the same overlay. Publish complete files only,
// and leave unchanged files alone on a warm build.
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

func rewrite(path string, src []byte) ([]byte, error) {
	if !bytes.Contains(src, []byte("defer ")) || (!bytes.Contains(src, []byte("Unlock")) && !bytes.Contains(src, []byte(".Stop()"))) {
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
		var used map[string]bool
		var defs map[string]int
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.ForStmt, *ast.RangeStmt, *ast.LabeledStmt:
				return false
			case *ast.DeferStmt:
				sel, ok := s.Call.Fun.(*ast.SelectorExpr)
				if !ok || len(s.Call.Args) != 0 {
					return true
				}
				id, method := selector(sel)
				name := "unlock"
				switch sel.Sel.Name {
				case "Unlock", "RUnlock", "UnlockIO", "RUnlockIO":
					if locks != 0 {
						name = fmt.Sprintf("unlock%d", locks+1)
					}
				case "Stop":
					name = "stop_" + id
				default:
					return true
				}
				if used == nil {
					used, defs = names(fn)
				}
				if id == "" || used == nil || defs[id] > 1 || used[name] {
					return true
				}
				start, end := fs.File(s.Pos()).Offset(s.Pos()), fs.File(s.End()).Offset(s.End())
				if string(src[start:end]) != "defer "+method+"()" {
					return true
				}
				if sel.Sel.Name != "Stop" {
					locks++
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

// Allow only a name followed by selectors, with no calls or indexing.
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

// Count bindings conservatively across the whole function, including closures.
// A new declaration must not hide a name or invalidate a forward goto.
func names(fn *ast.FuncDecl) (map[string]bool, map[string]int) {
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
		case *ast.BranchStmt:
			if s.Tok == token.GOTO {
				return nil, nil
			}
		}
	}
	return used, defs
}
