package diffview

import (
	"fmt"
	"testing"
)

func marked(s string, rs []Range) string {
	out := ""
	at := 0
	for _, r := range rs {
		out += s[at:r.Start] + "[" + s[r.Start:r.End] + "]"
		at = r.End
	}
	return out + s[at:]
}

// TestWordsMarksEachChangedWord: two words changed apart leave the words
// between them unmarked, a renamed word is marked whole, and a rewritten
// line is not marked at all.
func TestWordsMarksEachChangedWord(t *testing.T) {
	for _, c := range []struct{ old, new, wantOld, wantNew string }{
		{"\treturn alpha + beta * gamma", "\treturn ALPHA + beta * GAMMA", "\treturn [alpha] + beta * [gamma]", "\treturn [ALPHA] + beta * [GAMMA]"},
		{"func Old() error {", "func Renamed() error {", "func [Old]() error {", "func [Renamed]() error {"},
		{"x := compute(a, b)", "x := compute(a, b, c)", "x := compute(a, b)", "x := compute(a, b[, c])"},
		{"\tlog.Println(\"starting the server\")", "\tfmt.Fprintf(os.Stderr, \"%d\\n\", n)", "\tlog.Println(\"starting the server\")", "\tfmt.Fprintf(os.Stderr, \"%d\\n\", n)"},
		{"one two three", "one TWO FOUR three", "one [two] three", "one [TWO FOUR] three"},
	} {
		o, n := Words(c.old, c.new)
		if got := marked(c.old, o); got != c.wantOld {
			t.Errorf("old %q: got %q, want %q", c.old, got, c.wantOld)
		}
		if got := marked(c.new, n); got != c.wantNew {
			t.Errorf("new %q: got %q, want %q", c.new, got, c.wantNew)
		}
	}
}

func ExampleWords() {
	o, n := Words("total := price * count", "total := price * qty")
	fmt.Println(o, n)
	// Output: [{17 22}] [{17 20}]
}
