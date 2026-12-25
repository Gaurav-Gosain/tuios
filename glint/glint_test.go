package glint

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func dump(l Lang, src string) string {
	var b strings.Builder
	var st State
	var toks []Token
	for _, line := range strings.Split(src, "\n") {
		st, toks = l.Line(st, line, toks[:0])
		for start, t := range Spans(toks) {
			text := line[start:t.End()]
			if t.Class() == Text {
				b.WriteString(text)
				continue
			}
			b.WriteByte('[')
			b.WriteString(t.Class().CSS())
			b.WriteByte(' ')
			b.WriteString(text)
			b.WriteByte(']')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestDump prints the tokens of the file GLINT_DUMP names.
func TestDump(t *testing.T) {
	path := os.Getenv("GLINT_DUMP")
	if path == "" {
		t.Skip("set GLINT_DUMP to a file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	first, _, _ := strings.Cut(src, "\n")
	l := Detect(path, first)
	if n := os.Getenv("GLINT_LANG"); n != "" {
		l = ByName(n)
	}
	t.Logf("lang %s\n%s", l.Name(), dump(l, src))
}

func checkLine(t testing.TB, l Lang, line string, toks []Token) {
	t.Helper()
	prev := 0
	for i, tk := range toks {
		e := tk.End()
		if e <= prev {
			t.Fatalf("%s: token %d ends at %d, not after %d: %q", l.Name(), i, e, prev, line)
		}
		if e > len(line) {
			t.Fatalf("%s: token %d ends at %d past the line (%d): %q", l.Name(), i, e, len(line), line)
		}
		if e < len(line) && !utf8.RuneStart(line[e]) && utf8.ValidString(line) {
			t.Fatalf("%s: token %d ends inside a rune at %d: %q", l.Name(), i, e, line)
		}
		if tk.Class() >= classCount {
			t.Fatalf("%s: token %d has class %d", l.Name(), i, tk.Class())
		}
		prev = e
	}
	if prev != len(line) {
		t.Fatalf("%s: tokens end at %d, line is %d: %q", l.Name(), prev, len(line), line)
	}
}

func TestCSSNames(t *testing.T) {
	want := map[Class]string{Text: "", Error: "err", Keyword: "k", KeywordType: "kt", NameFunction: "nf",
		StringDouble: "s2", CommentPreprocFile: "cpf", CommentSingle: "c1", GenericUnderline: "gl", NumberOct: "mo"}
	for c, w := range want {
		if got := c.CSS(); got != w {
			t.Errorf("%d.CSS() = %q, want %q", c, got, w)
		}
	}
	if KeywordType.Category() != Keyword || StringDouble.Category() != String || CommentSingle.Category() != Comment {
		t.Error("Category")
	}
}

func TestLangTableIntegrity(t *testing.T) {
	ensureLangs()
	if pythonSpec == nil || pythonSpec != langs[langPython].code {
		t.Fatal("pythonSpec mismatch")
	}
	if langs[langHCL].code != langs[langTerraform].code {
		t.Fatal("hcl and terraform should share codeSpec")
	}
	if langs[langSCSS].code != langs[langSass].code {
		t.Fatal("scss and sass should share codeSpec")
	}
	if langJinjaCode.code == nil || langLiquidCode.code == nil || langHbsCode.code == nil {
		t.Fatal("template codeSpec missing")
	}
	for i := Lang(1); i < langCount; i++ {
		if langs[i].name == "" {
			t.Fatalf("lang %d has empty name", i)
		}
		if langs[i].scan == nil {
			t.Fatalf("lang %d (%s) has nil scan", i, langs[i].name)
		}
	}
}
