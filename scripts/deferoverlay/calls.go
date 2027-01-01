package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
)

const errfmtPath = `"github.com/Gaurav-Gosain/tuios/internal/errfmt"`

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
		used, defs, _ := names(fn)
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

func imports(file *ast.File, path string) bool {
	for _, imp := range file.Imports {
		if imp.Name == nil && imp.Path.Value == path {
			return true
		}
	}
	return false
}
