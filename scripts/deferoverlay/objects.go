package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
)

const jsonxPath = `"github.com/Gaurav-Gosain/tuios/internal/jsonx"`
const objectImport = "; import " + jsonxPath
const objectPrefix = "map[string]any{"

type edit struct {
	start, end int
	text       string
}

func applyEdits(src []byte, edits []edit) []byte {
	if len(edits) == 0 {
		return src
	}
	slices.SortStableFunc(edits, func(a, b edit) int {
		if a.start == b.start {
			return a.end - b.end
		}
		return a.start - b.start
	})
	var buf bytes.Buffer
	last := 0
	for _, e := range edits {
		buf.Write(src[last:e.start])
		buf.WriteString(e.text)
		last = e.end
	}
	buf.Write(src[last:])
	return buf.Bytes()
}

func rewriteObjects(rel string, src []byte) ([]byte, error) {
	switch filepath.ToSlash(filepath.Dir(rel)) {
	case "cmd/tuios", "internal/session", "internal/app", "internal/herdrcli",
		"internal/tmuxcompat", "internal/mcp", "internal/agenthook", "internal/integration":
	default:
		return src, nil
	}
	if !bytes.Contains(src, []byte(objectPrefix)) {
		return src, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) {
		return src, err
	}
	hasImport := imports(file, jsonxPath)
	if !hasImport && bytes.Contains(src, []byte("jsonx")) {
		return src, nil
	}
	offset := fs.File(file.Pos()).Offset
	var edits []edit
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !bytes.Contains(src[offset(fn.Body.Pos()):offset(fn.End())], []byte(objectPrefix)) {
			continue
		}
		used, defs, _ := names(fn)
		if used == nil || defs["jsonx"] != 0 || defs["any"] != 0 || defs["string"] != 0 {
			continue
		}
		for node := range ast.Preorder(fn.Body) {
			if block, ok := node.(*ast.BlockStmt); ok {
				edits = appendWrites(edits, block, defs, src, offset)
				continue
			}
			lit, ok := node.(*ast.CompositeLit)
			if !ok || len(lit.Elts) == 0 || string(src[offset(lit.Pos()):offset(lit.Lbrace)+1]) != objectPrefix {
				continue
			}
			edits = appendObject(edits, lit, offset)
		}
	}
	if len(edits) > 0 && !hasImport {
		end := offset(file.Name.End())
		edits = append(edits, edit{end, end, objectImport})
	}
	return applyEdits(src, edits), nil
}

func appendObject(edits []edit, lit *ast.CompositeLit, offset func(token.Pos) int) []edit {
	for _, elt := range lit.Elts {
		pair, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return edits
		}
		key, ok := pair.Key.(*ast.BasicLit)
		if !ok || key.Kind != token.STRING {
			return edits
		}
	}
	small := len(lit.Elts) <= 4
	open, closeObj := "jsonx.Object([]jsonx.Field{", "})"
	if small {
		open, closeObj = "jsonx.Object"+strconv.Itoa(len(lit.Elts))+"(", ")"
	}
	start, end := offset(lit.Pos()), offset(lit.Rbrace)
	edits = append(edits, edit{start, start + len(objectPrefix), open}, edit{end, end + 1, closeObj})
	for _, elt := range lit.Elts {
		colon := offset(elt.(*ast.KeyValueExpr).Colon)
		if small {
			edits = append(edits, edit{colon, colon + 1, ","})
		} else {
			a, b := offset(elt.Pos()), offset(elt.End())
			edits = append(edits, edit{a, a, "{Key:"}, edit{colon, colon + 1, ",Value:"}, edit{b, b, "}"})
		}
	}
	return edits
}

func appendWrites(edits []edit, block *ast.BlockStmt, defs map[string]int, src []byte, offset func(token.Pos) int) []edit {
	for i, stmt := range block.List {
		decl, ok := stmt.(*ast.AssignStmt)
		if !ok || decl.Tok != token.DEFINE || len(decl.Lhs) != 1 || len(decl.Rhs) != 1 {
			continue
		}
		id, ok := decl.Lhs[0].(*ast.Ident)
		if !ok || defs[id.Name] != 1 {
			continue
		}
		lit, ok := decl.Rhs[0].(*ast.CompositeLit)
		if !ok || string(src[offset(lit.Pos()):offset(lit.Lbrace)+1]) != objectPrefix {
			continue
		}
		for _, later := range block.List[i+1:] {
			for node := range ast.Preorder(later) {
				assign, ok := node.(*ast.AssignStmt)
				if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
					continue
				}
				index, ok := assign.Lhs[0].(*ast.IndexExpr)
				if !ok {
					continue
				}
				key, ok := index.Index.(*ast.BasicLit)
				if !ok || key.Kind != token.STRING {
					continue
				}
				a, b, end := offset(assign.Pos()), offset(assign.Rhs[0].Pos()), offset(assign.End())
				if string(src[a:b]) != id.Name+"["+key.Value+"] = " {
					continue
				}
				edits = append(edits, edit{a, b, "jsonx.Set(" + id.Name + ", " + key.Value + ", "}, edit{end, end, ")"})
			}
		}
	}
	return edits
}
