package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestPrintCalls(t *testing.T) {
	const prefix = "package main\nimport \"fmt\"\nfunc f() {\n"
	const blank = "package main\nimport _ \"fmt\"\nfunc f() {\n"
	for _, tt := range []struct{ in, want string }{
		{`fmt.Printf("%d", a)`, blank + `cliPrintf1("%d", a)`},
		{`fmt.Fprintf(w, s, a, b, c, d)`, blank + `cliFprintf4(w, s, a, b, c, d)`},
		{`fmt.Fprintf(w, s, fmt.Sprint(a), b)`, prefix + `cliFprintf2(w, s, fmt.Sprint(a), b)`},
		{`fmt.Fprintln(w, "a%")`, blank + `cliWrite(w, "a%"+"\n")`},
		{`fmt.Println("b\n")`, blank + `cliWriteStdout("b\n"+"\n")`},
		{`fmt.Printf(s, args...)`, ""},
		{`fmt.Printf(s, a, b, c, d, e)`, ""},
		{`fmt.Println(f())`, ""},
		{`fmt.Fprintln(w, "x", "y")`, ""},
		{`fmt := other; fmt.Printf(s, a)`, ""},
		{`cliPrintf1 := other; fmt.Printf(s, a)`, ""},
	} {
		src := []byte(prefix + tt.in + "\n}")
		want := string(src)
		if tt.want != "" {
			want = tt.want + "\n}"
		}
		got, err := rewritePrint("cmd/tuios/x.go", src)
		if err != nil || string(got) != want {
			t.Errorf("rewrite %q got %q, %v, want %q", tt.in, got, err, want)
		}
		for _, path := range []string{"cmd/tuios/print_fixed.go", "cmd/tuios/mermaid_live.go", "internal/app/x.go"} {
			if got, err := rewritePrint(path, src); err != nil || !bytes.Equal(got, src) {
				t.Errorf("rewrite changed %s for %q", path, tt.in)
			}
		}
	}
}

func undoPrint(t *testing.T, path string, src []byte) []byte {
	t.Helper()
	if !bytes.Contains(src, []byte("cliWrite")) && !bytes.Contains(src, []byte("cliPrintf")) && !bytes.Contains(src, []byte("cliFprintf")) {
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
		start, end := offset(call.Fun.Pos()), offset(call.Fun.End())
		name := string(src[start:end])
		switch name {
		case "cliPrintf1", "cliPrintf2", "cliPrintf3", "cliPrintf4",
			"cliFprintf1", "cliFprintf2", "cliFprintf3", "cliFprintf4":
			edits = append(edits, edit{start, end, "fmt." + name[3:len(name)-1]})
		case "cliWrite", "cliWriteStdout":
			fn := "fmt.Fprintln"
			if name == "cliWriteStdout" {
				fn = "fmt.Println"
			}
			line := call.Args[len(call.Args)-1].(*ast.BinaryExpr)
			a, b := offset(line.X.End()), offset(line.End())
			if string(src[a:b]) != `+"\n"` {
				t.Fatal("wrong line ending", path)
			}
			edits = append(edits, edit{start, end, fn}, edit{a, b, ""})
		}
	}
	return bytes.Replace(applyEdits(src, edits), []byte(`_ "fmt"`), []byte(`"fmt"`), 1)
}
