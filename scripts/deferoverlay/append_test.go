package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestRewriteAppend(t *testing.T) {
	const prefix = "package p\nfunc f() {\n"
	const rel = "internal/session/x.go"
	cache := map[string]*pkgAppendInfo{
		"internal/session": {
			structs: map[string]bool{"item": true},
			counts:  map[string]int{"struct:item:1": 4, "struct:item:...": 4},
		},
	}
	for _, tt := range []struct{ in, want string }{
		{`var s []string; s = append(s, "a")`, `var s []string; s = slicex.AppendString(s, "a")`},
		{`s := []string{}; s = append(s, "a", "b")`, `s := []string{}; s = slicex.AppendString2(s, "a", "b")`},
		{`s := make([]string, 0, 4); s = append(s, other...)`, `s := make([]string, 0, 4); s = slicex.AppendStrings(s, other)`},
		{`var b []byte; b = append(b, 'x')`, `var b []byte; b = slicex.AppendByte(b, 'x')`},
		{`var b []byte; b = append(b, "xy"...)`, `var b []byte; b = slicex.AppendBytes(b, "xy")`},
		{`var xs []int; xs = append(xs, 1, 2)`, `var xs []int; xs = slicex.AppendInt2(xs, 1, 2)`},
		{`var xs []int; xs = append(xs, other...)`, `var xs []int; xs = slicex.AppendInts(xs, other)`},
		{`var xs []any; xs = append(xs, 1)`, `var xs []any; xs = slicex.AppendAny(xs, 1)`},
		{`var xs []any; xs = append(xs, other...)`, `var xs []any; xs = slicex.AppendAnys(xs, other)`},
		{`var s []string; s = append(s, "a", "b", "c", "d")`, `var s []string; s = slicex.AppendString4(s, "a", "b", "c", "d")`},
		{`m := make(map[int][]int); m[1] = append(m[1], 2)`, `m := make(map[int][]int); m[1] = slicex.AppendInt(m[1], 2)`},
		{`var s []string; s = append(s[:1], s[2:]...)`, `var s []string; s = slicex.AppendStrings(s[:1], s[2:])`},
		{`s := append([]string{"a"}, other...)`, `s := slicex.AppendStrings([]string{"a"}, other)`},
		{`b := append([]byte(nil), other...)`, `b := slicex.AppendBytes([]byte(nil), other)`},
		{`var p *[]string; *p = append(*p, "a")`, `var p *[]string; *p = slicex.AppendString(*p, "a")`},
		{`var ps []*item; ps = append(ps, nil)`, `var ps []*item; ps = slicex.Append(ps, nil)`},
		{`var xs []item; xs = append(xs, item{})`, `var xs []item; xs = slicex.Append(xs, item{})`},
		{`var xs []item; xs = append(xs, item{}, item{})`, ""},
		{`var xs []item; xs = append(xs, make([]item, 4)...)`, ""},
		{`var b []byte; b = append(b, make([]byte, 8)...)`, ""},
		{`var b []byte; b = append(b, make([]byte, 8)[:4]...)`, ""},
		{`var b []byte; s := "hi"; b = append(b, []byte(s)...)`, ""},
		{`var b []byte; s := []byte("hi"); b = append(b, string(s)...)`, ""},
		{`append := 1; _ = append`, ""},
		{`slicex := 1; var s []string; s = append(s, "a"); _ = slicex`, ""},
	} {
		src := []byte(prefix + tt.in + "\n}")
		want := string(src)
		if tt.want != "" {
			want = strings.Replace(prefix, "package p", "package p"+slicexImport, 1) + tt.want + "\n}"
		}
		got, err := rewriteAppend(".", rel, src, cache)
		if err != nil || string(got) != want {
			t.Errorf("rewriteAppend %q got %q, %v, want %q", tt.in, got, err, want)
		}
		other, err := rewriteAppend(".", "internal/input/x.go", src, cache)
		if err != nil || !bytes.Equal(src, other) {
			t.Errorf("changed excluded package for %q", tt.in)
		}
	}
}

func undoAppend(t *testing.T, path string, src []byte) []byte {
	t.Helper()
	if !bytes.Contains(src, []byte("slicex.Append")) {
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
		start, lparen := offset(call.Pos()), offset(call.Lparen)
		name := string(src[start:lparen])
		switch name {
		case "slicex.Append", "slicex.Append2", "slicex.Append3", "slicex.Append4",
			"slicex.AppendString", "slicex.AppendString2", "slicex.AppendString3", "slicex.AppendString4",
			"slicex.AppendByte", "slicex.AppendByte2", "slicex.AppendByte3", "slicex.AppendByte4",
			"slicex.AppendInt", "slicex.AppendInt2",
			"slicex.AppendAny", "slicex.AppendAny2":
			edits = append(edits, edit{start, lparen, "append"})
		case "slicex.AppendStrings", "slicex.AppendBytes", "slicex.AppendInts", "slicex.AppendAnys", "slicex.AppendSlice":
			argEnd := offset(call.Args[1].End())
			edits = append(edits, edit{start, lparen, "append"}, edit{argEnd, argEnd, "..."})
		}
	}
	return bytes.Replace(applyEdits(src, edits), []byte(slicexImport), nil, 1)
}
