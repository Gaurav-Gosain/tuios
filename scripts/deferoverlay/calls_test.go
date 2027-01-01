package main

import "testing"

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
