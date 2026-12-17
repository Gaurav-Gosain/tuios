package behavior

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func keys(e *TextEdit, ks ...string) Result {
	var r Result
	for _, k := range ks {
		if utf8.RuneCountInString(k) == 1 || (!strings.Contains(k, "+") && !isKeyName(k)) {
			r = e.Key(k, k)
			continue
		}
		r = e.Key(k, "")
	}
	return r
}

func isKeyName(k string) bool {
	switch k {
	case "left", "right", "up", "down", "home", "end", "backspace", "delete", "enter", "esc", "tab", "space":
		return true
	}
	return false
}

func show(e *TextEdit) string {
	v := e.text
	lo, hi, ok := e.Selection()
	if ok {
		return v[:lo] + "[" + v[lo:hi] + "]" + v[hi:]
	}
	return v[:e.caret] + "|" + v[e.caret:]
}

func TestTypingAndClusters(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"types", []string{"a", "b", "c"}, "abc|"},
		{"left steps a cluster", []string{"a", "é", "b", "left", "left"}, "a|éb"},
		{"zwj emoji is one step", []string{"x", "👩‍💻", "y", "left", "left"}, "x|👩‍💻y"},
		{"combining mark joins", []string{"e", "\u0301", "left"}, "|e\u0301"},
		{"backspace takes a wide cluster", []string{"日", "本", "backspace"}, "日|"},
		{"backspace takes the emoji whole", []string{"👍🏽", "backspace"}, "|"},
		{"delete under the caret", []string{"a", "b", "home", "delete"}, "|b"},
		{"ctrl+d deletes", []string{"a", "b", "home", "ctrl+d"}, "|b"},
		{"space key", []string{"a", "space", "b"}, "a b|"},
		{"ctrl+a and ctrl+e", []string{"a", "b", "ctrl+a", "x", "ctrl+e", "y"}, "xaby|"},
		{"ctrl+k kills to the end", []string{"a", "b", "c", "left", "left", "ctrl+k"}, "a|"},
		{"ctrl+u kills to the start", []string{"a", "b", "c", "left", "ctrl+u"}, "|c"},
		{"ctrl shortcut with no text does nothing", []string{"a", "ctrl+q"}, "a|"},
		{"alt key with text does not type", []string{"a", "alt+x"}, "a|"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var e TextEdit
			keys(&e, tc.keys...)
			if got := show(&e); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWordRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule WordRule
		text string
		keys []string
		want string
	}{
		{"punct: alt+backspace stops at a slash", WordPunct, "src/dir1/dir2", []string{"alt+backspace"}, "src/dir1/|"},
		{"punct: twice", WordPunct, "src/dir1/dir2", []string{"ctrl+w", "ctrl+w"}, "src/|"},
		{"punct: dot", WordPunct, "my notes.txt", []string{"ctrl+backspace"}, "my notes.|"},
		{"space: whole token", WordSpace, "see src/dir1/dir2", []string{"ctrl+w"}, "see |"},
		{"punct: alt+left", WordPunct, "foo-bar baz", []string{"alt+left", "alt+left"}, "foo-|bar baz"},
		{"space: ctrl+left", WordSpace, "foo-bar baz", []string{"ctrl+left", "ctrl+left"}, "|foo-bar baz"},
		{"alt+b and alt+f", WordPunct, "one two", []string{"alt+b", "alt+b", "alt+f"}, "one| two"},
		{"alt+d deletes the next word", WordPunct, "one two", []string{"home", "alt+d"}, "| two"},
		{"unicode words", WordPunct, "naïve café", []string{"ctrl+w"}, "naïve |"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := TextEdit{Words: tc.rule}
			e.SetValue(tc.text)
			keys(&e, tc.keys...)
			if got := show(&e); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"shift+left selects", []string{"shift+left", "shift+left"}, "hello wor[ld]"},
		{"typing replaces", []string{"shift+left", "shift+left", "X"}, "hello worX|"},
		{"left collapses to the start", []string{"shift+left", "shift+left", "left"}, "hello wor|ld"},
		{"right collapses to the end", []string{"home", "shift+right", "right"}, "h|ello world"},
		{"word select", []string{"ctrl+shift+left"}, "hello [world]"},
		{"alt shift word", []string{"home", "alt+shift+right"}, "[hello] world"},
		{"shift+home", []string{"shift+home"}, "[hello world]"},
		{"select all then delete", []string{"super+a", "backspace"}, "|"},
		{"ctrl+shift+a", []string{"ctrl+shift+a"}, "[hello world]"},
		{"ctrl+x cuts", []string{"shift+left", "ctrl+x"}, "hello worl|"},
		{"word delete takes the selection", []string{"shift+left", "shift+left", "ctrl+w"}, "hello wor|"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var e TextEdit
			e.SetValue("hello world")
			keys(&e, tc.keys...)
			if got := show(&e); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCopyIntent(t *testing.T) {
	var e TextEdit
	e.SetValue("hello")
	if r := keys(&e, "ctrl+c"); r.Handled {
		t.Fatal("ctrl+c with nothing selected must reach the host")
	}
	r := keys(&e, "shift+left", "shift+left", "ctrl+c")
	if r.Intent != IntentCopy || e.Clip() != "lo" {
		t.Fatalf("copy: %+v clip %q", r, e.Clip())
	}
	r = keys(&e, "ctrl+x")
	if r.Intent != IntentCut || e.Value() != "hel" {
		t.Fatalf("cut: %+v value %q", r, e.Value())
	}
	s := TextEdit{Secret: true}
	s.SetValue("hunter2")
	s.SelectAll()
	if r := keys(&s, "ctrl+c"); r.Intent != IntentNone || s.Clip() != "" {
		t.Fatal("a secret field gave its text away")
	}
	if r := keys(&s, "ctrl+x"); r.Changed || s.Value() != "hunter2" {
		t.Fatal("a secret field cut its text")
	}
	s.SetValue("pass word")
	keys(&s, "ctrl+w")
	if s.Value() != "" {
		t.Fatalf("a secret word delete keeps %q, want the whole text gone", s.Value())
	}
}

func TestUndoGroups(t *testing.T) {
	var e TextEdit
	keys(&e, "h", "i", "space", "y", "o", "u")
	if !e.Undo() || e.Value() != "hi" {
		t.Fatalf("undo of a typed word: %q", e.Value())
	}
	e.Undo()
	if e.Value() != "" {
		t.Fatalf("second undo: %q", e.Value())
	}
	e.Redo()
	e.Redo()
	if e.Value() != "hi you" {
		t.Fatalf("redo: %q", e.Value())
	}
	keys(&e, "left", "X")
	keys(&e, "ctrl+z")
	if show(&e) != "hi yo|u" {
		t.Fatalf("a move ends the typing run: %q", show(&e))
	}
	keys(&e, "ctrl+shift+z")
	if e.Value() != "hi yoXu" {
		t.Fatalf("redo key: %q", e.Value())
	}
	keys(&e, "super+a", "backspace", "ctrl+z")
	if e.Value() != "hi yoXu" {
		t.Fatalf("undo of a selection delete: %q", e.Value())
	}
}

func TestUndoBounded(t *testing.T) {
	var e TextEdit
	for range undoSteps + 50 {
		e.Paste("ab")
	}
	if len(e.undo) != undoSteps {
		t.Fatalf("undo holds %d steps, want %d", len(e.undo), undoSteps)
	}
}

func TestChips(t *testing.T) {
	e := TextEdit{ChipLines: 3, ChipChars: 800, Words: WordSpace}
	keys(&e, "s", "e", "e", "space")
	big := "line1\nline2\nline3\nline4\n"
	e.Paste(big)
	keys(&e, "space", "o", "k")
	if got, want := e.Value(), "see "+big+" ok"; got != want {
		t.Fatalf("value %q, want %q", got, want)
	}
	if e.Chips() != 1 {
		t.Fatalf("chips %d", e.Chips())
	}
	var chip Glyph
	for _, g := range e.Glyphs() {
		if g.Kind == GlyphChip {
			chip = g
		}
	}
	c, ok := e.ChipAt(chip)
	if !ok || c.Label != "Pasted text #1 · 4 lines" || int(chip.W) != c.W {
		t.Fatalf("chip %+v %v", c, ok)
	}
	keys(&e, "left", "left", "left")
	keys(&e, "backspace")
	if e.Value() != "see  ok" {
		t.Fatalf("backspace on a chip: %q", e.Value())
	}
	keys(&e, "ctrl+z")
	if e.Value() != "see "+big+" ok" {
		t.Fatalf("undo brings the chip back: %q", e.Value())
	}
	if !e.ExpandChip() || e.Chips() != 0 || e.Value() != "see "+big+" ok" {
		t.Fatalf("expand: chips %d value %q", e.Chips(), e.Value())
	}
	f := TextEdit{ChipLines: 3}
	f.Paste("a\nb")
	if f.Chips() != 0 {
		t.Fatal("a short paste became a chip")
	}
	f.Paste(string(rune(chipBase)))
	if f.Chips() != 0 || strings.ContainsRune(f.Value(), chipBase) {
		t.Fatal("a chip rune got in from a paste")
	}
}

func TestSingleLine(t *testing.T) {
	e := TextEdit{SingleLine: true}
	e.Paste("one\ntwo\r\nthree\tfour")
	if e.Value() != "one two three four" {
		t.Fatalf("%q", e.Value())
	}
	if r := keys(&e, "ctrl+j"); r.Handled {
		t.Fatal("ctrl+j handled in a one-line field")
	}
	if r := keys(&e, "up"); r.Intent != IntentEdgeUp {
		t.Fatalf("up in a one-line field: %+v", r)
	}
	if r := keys(&e, "enter"); r.Handled {
		t.Fatal("enter is the component's")
	}
}

func TestClean(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"plain", "plain"},
		{"a\x1b[31mred\x1b[0m", "ared"},
		{"bell\a", "bell"},
		{"crlf\r\nx", "crlf\nx"},
		{"c1\u009bx", "c1x"},
		{"bad\xffbyte", "badbyte"},
		{"emoji 👍🏽", "emoji 👍🏽"},
	} {
		if got := Clean(tc.in, false); got != tc.want {
			t.Errorf("Clean(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMaxBytes(t *testing.T) {
	e := TextEdit{MaxBytes: 5}
	e.Insert("abcd")
	if e.Insert("ef") || e.Value() != "abcd" || e.Notice() == "" {
		t.Fatalf("over the limit: %q notice %q", e.Value(), e.Notice())
	}
	keys(&e, "e")
	if e.Value() != "abcde" || e.Notice() != "" {
		t.Fatalf("at the limit: %q", e.Value())
	}
	keys(&e, "super+a", "x")
	if e.Value() != "x" {
		t.Fatalf("typing over a selection counts it as gone: %q", e.Value())
	}
}

func TestWrapAndVertical(t *testing.T) {
	var e TextEdit
	e.SetWidth(10)
	e.SetValue("the quick brown fox jumps\nover")
	var got []string
	for _, r := range e.Rows() {
		got = append(got, e.text[e.Offset(r.Start):e.Offset(r.End)])
	}
	want := []string{"the quick ", "brown fox ", "jumps", "over"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("rows %q, want %q", got, want)
	}
	if r, c := e.CaretRow(); r != 3 || c != 4 {
		t.Fatalf("caret at %d,%d", r, c)
	}
	keys(&e, "up")
	if r, c := e.CaretRow(); r != 2 || c != 4 {
		t.Fatalf("after up: %d,%d", r, c)
	}
	keys(&e, "up", "up")
	if r, c := e.CaretRow(); r != 0 || c != 4 {
		t.Fatalf("up keeps the goal column: %d,%d", r, c)
	}
	if res := keys(&e, "up"); res.Intent != IntentEdgeUp {
		t.Fatalf("up on the first row: %+v", res)
	}
	keys(&e, "down", "end")
	if show(&e)[:20] != "the quick brown fox|" {
		t.Fatalf("end of a soft row stops before the blank: %q", show(&e))
	}
	keys(&e, "home")
	if r, c := e.CaretRow(); r != 1 || c != 0 {
		t.Fatalf("home goes to the start of the row: %d,%d", r, c)
	}
	keys(&e, "ctrl+end")
	if res := keys(&e, "down"); res.Intent != IntentEdgeDown {
		t.Fatalf("down on the last row: %+v", res)
	}
	keys(&e, "ctrl+home", "shift+down", "shift+down")
	if _, hi, ok := e.Selection(); !ok || hi != e.Offset(e.Rows()[2].Start) {
		t.Fatalf("shift+down selects by rows: %q", show(&e))
	}
}

func TestWideWrap(t *testing.T) {
	var e TextEdit
	e.SetWidth(5)
	e.SetValue("日本語のテキスト")
	for _, r := range e.Rows() {
		w := 0
		for _, g := range e.Glyphs()[r.Start:r.End] {
			w += int(g.W)
		}
		if w > 5 {
			t.Fatalf("row %v is %d wide", r, w)
		}
	}
}

func TestPointer(t *testing.T) {
	var e TextEdit
	e.SetWidth(20)
	e.SetValue("hello brave world\nsecond line")
	e.Click(0, 8, 1, false)
	if show(&e)[:9] != "hello br|" {
		t.Fatalf("click: %q", show(&e))
	}
	e.Click(0, 8, 2, false)
	if e.SelectedText() != "brave" {
		t.Fatalf("double click selects %q", e.SelectedText())
	}
	e.Click(1, 3, 3, false)
	if e.SelectedText() != "second line" {
		t.Fatalf("triple click selects %q", e.SelectedText())
	}
	e.Click(0, 0, 1, false)
	e.Drag(0, 5)
	if e.SelectedText() != "hello" {
		t.Fatalf("drag selects %q", e.SelectedText())
	}
	e.Click(0, 17, 1, true)
	if e.SelectedText() != "hello brave world" {
		t.Fatalf("shift click extends to %q", e.SelectedText())
	}
	e.Click(9, 99, 1, false)
	if e.Caret() != e.Len() {
		t.Fatal("a click past the end puts the caret at the end")
	}
}

func TestHistory(t *testing.T) {
	var h History
	var e TextEdit
	h.AddText("first")
	h.AddText("second")
	h.AddText("second")
	h.AddText("   ")
	if h.Len() != 2 {
		t.Fatalf("len %d", h.Len())
	}
	e.SetValue("draft")
	StepHistory(&e, &h, IntentEdgeUp)
	if e.Value() != "second" {
		t.Fatalf("up: %q", e.Value())
	}
	StepHistory(&e, &h, IntentEdgeUp)
	if StepHistory(&e, &h, IntentEdgeUp) || e.Value() != "first" {
		t.Fatalf("up past the oldest: %q", e.Value())
	}
	StepHistory(&e, &h, IntentEdgeDown)
	StepHistory(&e, &h, IntentEdgeDown)
	if e.Value() != "draft" || h.Walking() {
		t.Fatalf("down past the newest gives the draft back: %q", e.Value())
	}
	if h.Search("FIR", h.Len()) != 0 || h.Search("nope", h.Len()) != -1 {
		t.Fatal("search")
	}
	c := TextEdit{ChipLines: 1}
	c.Paste("a\nb\nc")
	h.Add(c.Draft())
	var d TextEdit
	StepHistory(&d, &h, IntentEdgeUp)
	if d.Chips() != 1 || d.Value() != "a\nb\nc" {
		t.Fatalf("chip lost: %d %q", d.Chips(), d.Value())
	}
	h2 := History{Max: 3}
	for i := range 10 {
		h2.AddText(strings.Repeat("x", i+1))
	}
	if h2.Len() != 3 || h2.Entry(0).String() != "xxxxxxxx" {
		t.Fatalf("max: %d %q", h2.Len(), h2.Entry(0).String())
	}
}

func TestSplitKey(t *testing.T) {
	for _, tc := range []struct {
		in   string
		mods keyMods
		base string
	}{
		{"a", 0, "a"},
		{"ctrl+shift+left", modCtrl | modShift, "left"},
		{"ctrl++", modCtrl, "+"},
		{"+", 0, "+"},
		{"alt+shift+right", modAlt | modShift, "right"},
	} {
		m, b := splitKey(tc.in)
		if m != tc.mods || b != tc.base {
			t.Errorf("splitKey(%q) = %v %q", tc.in, m, b)
		}
	}
}

func TestLayoutDoesNotAllocateWhenWarm(t *testing.T) {
	var e TextEdit
	e.SetWidth(30)
	e.SetValue(strings.Repeat("some words to wrap 日本 👍🏽 ", 40))
	e.Rows()
	n := testing.AllocsPerRun(100, func() {
		e.Key("left", "")
		_ = e.Rows()
		_ = e.Glyphs()
		_, _ = e.CaretRow()
	})
	if n != 0 {
		t.Fatalf("%v allocations per caret move and layout", n)
	}
}

var fuzzKeys = []string{
	"left", "right", "up", "down", "home", "end", "ctrl+home", "ctrl+end",
	"shift+left", "shift+right", "shift+up", "shift+down", "alt+left", "alt+right",
	"ctrl+shift+left", "backspace", "delete", "ctrl+w", "alt+d", "ctrl+u", "ctrl+k",
	"ctrl+z", "ctrl+shift+z", "ctrl+x", "super+a", "ctrl+j", "ctrl+e", "space",
}

func FuzzTextEdit(f *testing.F) {
	f.Add([]byte("hello\x01world\x05\x09"), "日本 👩‍💻 e\u0301")
	f.Add([]byte{0, 1, 2, 3, 200, 201}, "a\nb\nc\nd")
	f.Fuzz(func(t *testing.T, ops []byte, text string) {
		e := TextEdit{ChipLines: 2, MaxBytes: 4096}
		e.SetWidth(7)
		for _, op := range ops {
			switch {
			case op < 200:
				e.Key(fuzzKeys[int(op)%len(fuzzKeys)], "")
			case op < 220:
				e.Paste(text)
			case op < 240:
				e.Key("x", text)
			default:
				e.Click(int(op)%4, int(op)%9, int(op)%3+1, op%2 == 0)
			}
			if !utf8.ValidString(e.text) {
				t.Fatalf("invalid utf-8 %q", e.text)
			}
			if c := e.caret; c < 0 || c > len(e.text) || e.snap(c) != c {
				t.Fatalf("caret %d off a cluster boundary in %q", c, e.text)
			}
			if strings.ContainsFunc(e.Value(), isChip) {
				t.Fatal("a chip rune leaked into the value")
			}
			for _, r := range e.Rows() {
				if r.Start > r.End {
					t.Fatalf("row %+v", r)
				}
			}
		}
	})
}
