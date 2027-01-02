package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestFixedCalls(t *testing.T) {
	const prefix = "package p\nimport " + errfmtPath + "\nfunc f() {\n"
	for _, tt := range []struct{ in, want string }{
		{`errfmt.Errorf("%w", x)`, `errfmt.Errorf1("%w", x)`},
		{`errfmt.Errorf(s, errfmt.Errorf(t, a), b)`, `errfmt.Errorf2(s, errfmt.Errorf1(t, a), b)`},
		{`errfmt.Errorf(s, a, b, c, d)`, `errfmt.Errorf4(s, a, b, c, d)`},
		{`errfmt.Errorf(s)`, ""},
		{`errfmt.Errorf(s, a, b, c, d, e)`, ""},
		{`errfmt.Errorf(s, a...)`, ""},
		{`errfmt := other; errfmt.Errorf(s, a)`, ""},
		{`println("errfmt.Errorf(s, a)")`, ""},
	} {
		want := tt.want
		if want == "" {
			want = tt.in
		}
		got, err := rewriteCalls("x.go", []byte(prefix+tt.in+"\n}"))
		if err != nil || string(got) != prefix+want+"\n}" {
			t.Errorf("rewrite %q got %q, %v", tt.in, got, err)
		}
	}
}

func TestRewriteFmt(t *testing.T) {
	const prefix = "package p\nimport \"fmt\"\nfunc f() {\n"
	const blank = "package p" + errfmtImport + "\nimport _ \"fmt\"\nfunc f() {\n"
	const keepFmt = "package p" + errfmtImport + "\nimport \"fmt\"\nfunc f() {\n"
	for _, tt := range []struct{ in, want string }{
		{`fmt.Sprintf("%d", a)`, blank + `errfmt.Sprintf1("%d", a)`},
		{`fmt.Fprintf(w, "%s=%d", a, b)`, blank + `errfmt.Fprintf2(w, "%s=%d", a, b)`},
		{`fmt.Sprintf("%s %v", fmt.Sprint(a), b)`, keepFmt + `errfmt.Sprintf2("%s %v", fmt.Sprint(a), b)`},
		{`fmt.Sprintf(s, a...)`, ""},
		{`fmt.Sprintf(s, a, b, c, d, e)`, ""},
		{`fmt := other; fmt.Sprintf(s, a)`, ""},
	} {
		src := []byte(prefix + tt.in + "\n}")
		want := string(src)
		if tt.want != "" {
			want = tt.want + "\n}"
		}
		got, err := rewriteFmt("internal/app/x.go", src)
		if err != nil || string(got) != want {
			t.Errorf("rewriteFmt %q got %q, %v, want %q", tt.in, got, err, want)
		}
		if other, err := rewriteFmt("internal/errfmt/x.go", src); err != nil || !bytes.Equal(other, src) {
			t.Errorf("rewriteFmt changed internal/errfmt for %q", tt.in)
		}
		if other, err := rewriteFmt("internal/input/x.go", src); err != nil || !bytes.Equal(other, src) {
			t.Errorf("rewriteFmt changed internal/input for %q", tt.in)
		}
	}
}

func undoFmt(src []byte) []byte {
	if !bytes.Contains(src, []byte("errfmt.Sprintf")) && !bytes.Contains(src, []byte("errfmt.Fprintf")) {
		return src
	}
	out := string(src)
	for _, n := range []string{"1", "2", "3", "4"} {
		out = strings.ReplaceAll(out, "errfmt.Sprintf"+n+"(", "fmt.Sprintf(")
		out = strings.ReplaceAll(out, "errfmt.Fprintf"+n+"(", "fmt.Fprintf(")
	}
	out = strings.Replace(out, errfmtImport, "", 1)
	out = strings.Replace(out, `_ "fmt"`, `"fmt"`, 1)
	return []byte(out)
}
