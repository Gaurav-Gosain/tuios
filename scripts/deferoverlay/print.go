package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
)

func rewritePrint(rel string, src []byte) ([]byte, error) {
	if filepath.ToSlash(filepath.Dir(rel)) != "cmd/tuios" || !bytes.Contains(src, []byte(`"fmt"`)) {
		return src, nil
	}
	switch filepath.Base(rel) {
	case "print_fixed.go", "main.go", "root.go", "run.go", "daemon_start.go",
		"daemon_app_darwin.go", "mermaid_live.go", "pane_view_command.go":
		return src, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) || !imports(file, `"fmt"`) {
		return src, err
	}
	offset := fs.File(file.Pos()).Offset
	var edits []edit
	replaced := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		used, defs, _ := names(fn)
		if used == nil || defs["fmt"] != 0 {
			return src, nil
		}
		for node := range ast.Preorder(fn.Body) {
			call, ok := node.(*ast.CallExpr)
			if !ok || call.Ellipsis.IsValid() {
				continue
			}
			start, end := offset(call.Fun.Pos()), offset(call.Fun.End())
			name, newline := fixedPrint(string(src[start:end]), call.Args)
			if name == "" || used[name] {
				continue
			}
			edits = append(edits, edit{start, end, name})
			replaced++
			if newline {
				pos := offset(call.Args[len(call.Args)-1].End())
				edits = append(edits, edit{pos, pos, `+"\n"`})
			}
		}
	}
	if replaced == 0 {
		return src, nil
	}
	uses := 0
	for node := range ast.Preorder(file) {
		if sel, ok := node.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "fmt" {
				uses++
			}
		}
	}
	if replaced == uses {
		for _, imp := range file.Imports {
			if imp.Path.Value == `"fmt"` {
				pos := offset(imp.Pos())
				edits = append(edits, edit{pos, pos, "_ "})
			}
		}
	}
	return applyEdits(src, edits), nil
}

func fixedPrint(fun string, args []ast.Expr) (name string, newline bool) {
	n := len(args)
	switch fun {
	case "fmt.Fprintf":
		n -= 2
	case "fmt.Printf":
		n--
	case "fmt.Fprintln", "fmt.Println":
		if fun == "fmt.Fprintln" && n == 2 && stringLiteral(args[1]) {
			return "cliWrite", true
		}
		if fun == "fmt.Println" && n == 1 && stringLiteral(args[0]) {
			return "cliWriteStdout", true
		}
		return "", false
	default:
		return "", false
	}
	if n < 1 || n > 4 {
		return "", false
	}
	return "cli" + fun[4:] + strconv.Itoa(n), false
}

func stringLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING
}
