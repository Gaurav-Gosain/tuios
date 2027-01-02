package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
)

const errfmtPath = `"github.com/Gaurav-Gosain/tuios/internal/errfmt"`
const errfmtImport = "; import " + errfmtPath

func rewriteCalls(path string, src []byte) ([]byte, error) {
	if !bytes.Contains(src, []byte(errfmtPath)) {
		return src, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) {
		return src, err
	}
	if !imports(file, errfmtPath) {
		return src, nil
	}
	offset := fs.File(file.Pos()).Offset
	var buf bytes.Buffer
	last := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !bytes.Contains(src[offset(fn.Pos()):offset(fn.End())], []byte("errfmt.Errorf(")) {
			continue
		}
		used, defs := exprNames(fn)
		if used == nil || defs["errfmt"] != 0 {
			continue
		}
		for node := range ast.Preorder(fn.Body) {
			call, ok := node.(*ast.CallExpr)
			if !ok || call.Ellipsis.IsValid() || len(call.Args) < 2 || len(call.Args) > 5 {
				continue
			}
			end := offset(call.Lparen)
			if string(src[offset(call.Fun.Pos()):end]) != "errfmt.Errorf" {
				continue
			}
			buf.Write(src[last:end])
			buf.WriteString(strconv.Itoa(len(call.Args) - 1))
			last = end
		}
	}
	if last == 0 {
		return src, nil
	}
	buf.Write(src[last:])
	return buf.Bytes(), nil
}

func rewriteFmt(rel string, src []byte) ([]byte, error) {
	dir := filepath.ToSlash(filepath.Dir(rel))
	if !allowAppendPackage(rel) || dir == "internal/errfmt" || (dir == "cmd/tuios" && filepath.Base(rel) == "print_fixed.go") {
		return src, nil
	}
	if !bytes.Contains(src, []byte(`"fmt"`)) {
		return src, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) || !imports(file, `"fmt"`) {
		return src, err
	}
	hasImport := imports(file, errfmtPath)
	if !hasImport && bytes.Contains(src, []byte("errfmt")) {
		return src, nil
	}
	offset := fs.File(file.Pos()).Offset
	var edits []edit
	replaced := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		_, defs := exprNames(fn)
		if defs["fmt"] != 0 || defs["errfmt"] != 0 {
			continue
		}
		for node := range ast.Preorder(fn.Body) {
			call, ok := node.(*ast.CallExpr)
			if !ok || call.Ellipsis.IsValid() {
				continue
			}
			start, end := offset(call.Fun.Pos()), offset(call.Fun.End())
			fun := string(src[start:end])
			var name string
			switch fun {
			case "fmt.Sprintf":
				if n := len(call.Args) - 1; n >= 1 && n <= 4 {
					name = "errfmt.Sprintf" + strconv.Itoa(n)
				}
			case "fmt.Fprintf":
				if n := len(call.Args) - 2; n >= 1 && n <= 4 {
					name = "errfmt.Fprintf" + strconv.Itoa(n)
				}
			}
			if name == "" {
				continue
			}
			edits = append(edits, edit{start, end, name})
			replaced++
		}
	}
	if replaced == 0 {
		return src, nil
	}
	if !hasImport {
		end := offset(file.Name.End())
		edits = append(edits, edit{end, end, errfmtImport})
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
			if imp.Name == nil && imp.Path.Value == `"fmt"` {
				pos := offset(imp.Pos())
				edits = append(edits, edit{pos, pos, "_ "})
			}
		}
	}
	return applyEdits(src, edits), nil
}

func imports(file *ast.File, path string) bool {
	for _, imp := range file.Imports {
		if imp.Name == nil && imp.Path.Value == path {
			return true
		}
	}
	return false
}
