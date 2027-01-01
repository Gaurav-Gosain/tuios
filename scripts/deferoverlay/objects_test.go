package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestObjects(t *testing.T) {
	const prefix = "package p\nfunc f() {\n"
	const rel = "internal/session/x.go"
	for _, tt := range []struct{ in, want string }{
		{`m := map[string]any{"x": 1}`, `m := jsonx.Object1("x", 1)`},
		{`m := map[string]any{"x": f(), "y": map[string]any{"z": nil}}`, `m := jsonx.Object2("x", f(), "y", jsonx.Object1("z", nil))`},
		{`m := map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": map[string]any{"z": 5}}`, `m := jsonx.Object([]jsonx.Field{{Key:"a",Value: 1}, {Key:"b",Value: 2}, {Key:"c",Value: 3}, {Key:"d",Value: 4}, {Key:"e",Value: jsonx.Object1("z", 5)}})`},
		{`m := map[string]any{}`, ""},
		{`m := map[string]any{}; m["a"] = map[string]any{"x": v}`, `m := map[string]any{}; jsonx.Set(m, "a", jsonx.Object1("x", v))`},
		{`m := map[string]any{}; if ok { m["a"] = f() }`, `m := map[string]any{}; if ok { jsonx.Set(m, "a", f()) }`},
		{`m := map[string]any{}; if ok { m := other; m["a"] = f() }`, ""},
		{`if ok { m := map[string]any{} }; m["a"] = f()`, ""},
		{`m := map[string]any{}; m[k] = v; m["a"], m["b"] = f()`, ""},
		{`m := map[string]any{}; m["a"] /* keep */ = v`, ""},
		{`m := map[string]any{"x": 1, k: v}`, ""},
		{`m := map[string]string{"x": "y"}`, ""},
		{`jsonx := other; m := map[string]any{"x": jsonx}`, ""},
		{`type any int; m := map[string]any{"x": 1}`, ""},
	} {
		src := []byte(prefix + tt.in + "\n}")
		want := string(src)
		if tt.want != "" {
			want = strings.Replace(prefix, "package p", "package p"+objectImport, 1) + tt.want + "\n}"
		}
		got, err := rewriteObjects(rel, src)
		if err != nil || string(got) != want {
			t.Errorf("rewrite %q got %q, %v, want %q", tt.in, got, err, want)
		}
		other, err := rewriteObjects("vt/x.go", src)
		if err != nil || !bytes.Equal(src, other) {
			t.Errorf("changed another module for %q", tt.in)
		}
	}
}

func undoObjects(t *testing.T, path string, src []byte) []byte {
	t.Helper()
	if !bytes.Contains(src, []byte("jsonx.Object")) && !bytes.Contains(src, []byte("jsonx.Set(")) {
		return src
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	offset := fs.File(file.Pos()).Offset
	var edits []edit
	for node := range ast.Preorder(file) {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			continue
		}
		start, end := offset(call.Pos()), offset(call.Rparen)
		name := string(src[start:offset(call.Lparen)])
		switch name {
		case "jsonx.Set":
			id := call.Args[0].(*ast.Ident)
			key := call.Args[1].(*ast.BasicLit)
			edits = append(edits, edit{start, offset(call.Args[2].Pos()), id.Name + "[" + key.Value + "] = "}, edit{end, end + 1, ""})
		case "jsonx.Object1", "jsonx.Object2", "jsonx.Object3", "jsonx.Object4":
			if len(call.Args) != 2*int(name[len(name)-1]-'0') {
				t.Fatal("wrong object arity", path)
			}
			edits = append(edits, edit{start, offset(call.Lparen) + 1, objectPrefix}, edit{end, end + 1, "}"})
			for i := 0; i < len(call.Args); i += 2 {
				k := offset(call.Args[i].End())
				edits = append(edits, edit{k, k + 1, ":"})
			}
		case "jsonx.Object":
			list := call.Args[0].(*ast.CompositeLit)
			edits = append(edits, edit{start, offset(list.Lbrace) + 1, objectPrefix}, edit{end, end + 1, ""})
			for _, item := range list.Elts {
				field := item.(*ast.CompositeLit)
				key := field.Elts[0].(*ast.KeyValueExpr).Value
				value := field.Elts[1].(*ast.KeyValueExpr)
				edits = append(edits, edit{offset(item.Pos()), offset(key.Pos()), ""}, edit{offset(key.End()), offset(value.Colon) + 1, ":"}, edit{offset(field.Rbrace), offset(item.End()), ""})
			}
		}
	}
	return bytes.Replace(applyEdits(src, edits), []byte(objectImport), nil, 1)
}
