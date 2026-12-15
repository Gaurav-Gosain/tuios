package glint

import (
	"strings"
	"testing"
)

// FuzzLines scans the input in one language, line by line, and checks the
// tokens of every line: in order, in bounds, on rune boundaries, covering
// the line. A panic or an endless loop fails the fuzzer too.
func FuzzLines(f *testing.F) {
	seeds := []string{
		"package main\nfunc main() { x := \"a\\n\" + `raw\nraw` }\n",
		"fn main() { let s = r#\"x\"#; /* a /* b */ c */ 'a' }",
		"def f(x):\n    return f'{x!r} {{}}' + '''doc\n'''\n",
		"const x = <div a={1}>{y}</div>; const r = /a[/]b/g; `a${b`c`}d`",
		"cat <<EOF\nhello $x\nEOF\necho \"$(ls \"$d\")\" ${a:-b}",
		"{\"a\": [1, 2.5e3, true, null], // c\n /* x */ \"b\": {}}",
		"key: |\n  text\nrun: echo $X\n- [a, b]: &x *y !t\n",
		"[a.b]\nk = \"\"\"\nx\n\"\"\"\narr = [\n 1, # c\n]\n",
		"# T\n```go\nfunc f() {}\n```\n*em* **st** [l](u) <!-- c\n-->\n",
		"\x00\xff\xfe\"\\",
		"\t\t\r\n\v\f",
	}
	for _, s := range seeds {
		for l := range Langs() {
			f.Add(uint8(l), s)
		}
	}
	f.Fuzz(func(t *testing.T, li uint8, src string) {
		l := Lang(int(li) % len(langs))
		var st State
		var toks []Token
		for _, line := range strings.Split(src, "\n") {
			st, toks = l.Line(st, line, toks[:0])
			checkLine(t, l, line, toks)
		}
	})
}
