package glint

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestShellBody(t *testing.T) {
	for _, tc := range []struct {
		open string
		l    Lang
		body string
	}{
		{"cat > x.py <<'SQL'", langPython, "def size(n): return n + 1"},
		{"tee -a x.json <<E", langJSON, `{"active": true}`},
		{"cat <<'E' >> \"foo bar.go\"", langGo, "var n int"},
		{"node > x.py <<JS", langPython, "def foo(): pass"},
		{"A=1 env -i B=2 sudo -u dev timeout 5 nice -n 3 python3 - <<'E'", langPython, "def foo(): pass"},
		{"node <<E | cat", langJavaScript, "const n = 5"},
		{"echo hi | bash -s <<E | tee x.py", langBash, "echo hi"},
		{"sh <<E", langBash, "echo hi"},
		{"ssh HOST 'bash -s' <<E", langBash, "echo hi"},
		{"psql <<E", langSQL, "SELECT * FROM users"},
		{"sqlite3 db <<E", langSQL, "SELECT 5"},
		{"ruby <<E", langRuby, "def size(n)"},
		{"perl <<'E'", langPerl, "my $a = 3"},
		{"jq . <<E", langJSON, `{"active": true}`},
		{"docker build -f - . <<E", langDocker, "FROM alpine"},
		{"cat <<-PY", langPython, "\treturn 42"},
		{"cat <<\\PYTHON", langPython, "print('$x')"},
		{"cat <<\"JSON\"", langJSON, `{"user":"$USER"}`},
		{"cat <<HTML", langHTML, "<em>hello</em>"},
		{"cat <<SQL", langSQL, "SELECT 42"},
		{"cat <<GO", langGo, "func run() {}"},
		{"cat <<JS", langJavaScript, "const n = 5"},
		{"cat <<YAML", langYAML, "key: true"},
	} {
		st, _ := langBash.Line(State{}, tc.open, nil)
		_, got := langBash.Line(st, tc.body, nil)
		_, want := tc.l.Line(State{}, tc.body, nil)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %s want %s", tc.open, dump(langBash, tc.open+"\n"+tc.body), dump(tc.l, tc.body))
		}
	}
}

func TestShellDocuments(t *testing.T) {
	for _, tc := range []struct {
		src   string
		words []string
	}{
		{"cat <<'END'\n#!/usr/bin/env python3\ndef f(): pass\nEND", []string{"[k def "}},
		{"cat <<E\ntext\n#!/bin/bash\necho hello\nE", []string{"[sh echo hello]"}},
		{"cat <<-PY <<'JSON'\n\treturn 1\n\tPY\n{\"key\":true}\nJSON\necho ok", []string{"[k \treturn ", "[kc true]", "[nb echo]"}},
		{"cat <<PY <<JSON <<'GO'\nreturn 1\nPY\n{\"key\":true}\nJSON\nfunc run() {}\nGO", []string{"[k return ", "[kc true]", "[nf run]"}},
		{"bash <<'OUT'\npython3 - <<'IN'\ndef f(): pass\nIN\necho ok\nOUT", []string{"[k def ", "[nb echo]"}},
		{"cat <<PY\nprint(\"$word $(echo hi)\")\nPY", []string{"[nv word]", "[nb echo]"}},
		{"python3 -c 'if True: print(42)'", []string{"[k if "}},
		{"node -e 'const x = 15'", []string{"[kd const "}},
		{"bash -c 'echo hi'", []string{"[nb echo]"}},
	} {
		got := dump(langBash, tc.src)
		for _, w := range tc.words {
			if !strings.Contains(got, w) {
				t.Errorf("missing %s in %s", w, got)
			}
		}
		var st State
		var toks []Token
		for line := range strings.SplitSeq(tc.src, "\n") {
			st, toks = langBash.Line(st, line, toks[:0])
			checkLine(t, langBash, line, toks)
		}
		if st != (State{}) {
			t.Errorf("%q: did not close: %v", tc.src, st)
		}
	}
}

func TestShellBodyState(t *testing.T) {
	lines := []string{"python3 - <<'END'", `doc = """first`, "return 3", `last"""`, "return 3", "END", "cat <<JSON", `{"value":"$name $(echo text)"}`, "JSON"}
	toks := make([]Token, 0, 128)
	if n := testing.AllocsPerRun(100, func() {
		var st State
		for i, line := range lines {
			st, toks = langBash.Line(st, line, toks[:0])
			if i == 2 && toks[0].Class().Category() != String || i == 4 && toks[0].Class() != Keyword {
				t.Fatalf("%s: %v", line, toks)
			}
		}
	}); n != 0 {
		t.Fatalf("%g allocations", n)
	}
}

func TestShellBytes(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const alphabet = "foo  \t$(){}'\"\\<>;#|\xff\x00\n12"
	for n := 0; n < 2000; n++ {
		b := make([]byte, r.IntN(140))
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		src := []string{"cat <<JSON\n", "python3 - <<END\n", "cat <<-SQL\n", "bash <<'OUT'\n", "bash -c '", ""}[n%6] + string(b)
		var st State
		var toks []Token
		var out strings.Builder
		for i, line := range strings.Split(src, "\n") {
			if i != 0 {
				out.WriteByte('\n')
			}
			st, toks = langBash.Line(st, line, toks[:0])
			checkLine(t, langBash, line, toks)
			for pos, tk := range Spans(toks) {
				out.WriteString(line[pos:tk.End()])
			}
		}
		if out.String() != src {
			t.Fatalf("%q became %q", src, out.String())
		}
	}
}

func TestShellShiftIsNotHeredoc(t *testing.T) {
	for _, s := range []string{"echo $((1 << 3))", "((bits << n))", "echo $(( (n+1) << 3 ))", "cat <<< word", "echo '<<EOF'"} {
		st, toks := langBash.Line(State{}, s, nil)
		if st != (State{}) {
			t.Errorf("%q left a pending shell state", s)
		}
		for _, tk := range toks {
			if tk.Class() == StringHeredoc {
				t.Errorf("%q starts a heredoc", s)
			}
		}
	}
}
