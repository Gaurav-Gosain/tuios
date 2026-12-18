package cell

import (
	"strings"
	"testing"
)

func checkWide(t *testing.T, b *Buffer) {
	t.Helper()
	for y := range b.H {
		row := b.Row(y)
		for x, c := range row {
			switch c.Width {
			case 0:
				if x == 0 || row[x-1].Width != 2 {
					t.Fatalf("row %d col %d: continuation without its wide cell", y, x)
				}
			case 2:
				if x+1 >= len(row) || row[x+1].Width != 0 {
					t.Fatalf("row %d col %d: wide cell without its continuation", y, x)
				}
			}
		}
	}
}

func TestSetStringAndWide(t *testing.T) {
	b := NewBuffer(10, 2, nil)
	if x := b.SetString(0, 0, "ab日本語cd", 0); x != 10 {
		t.Fatalf("end x = %d", x)
	}
	if got := b.String(); got != "ab日本語cd\n" {
		t.Fatalf("got %q", got)
	}
	b.SetString(3, 0, "x", 0)
	checkWide(t, b)
	if got := strings.Split(b.String(), "\n")[0]; got != "ab x本語cd" {
		t.Fatalf("got %q", got)
	}
	b.SetString(8, 1, "日本", 0)
	checkWide(t, b)
	if got := strings.Split(b.String(), "\n")[1]; got != "        日" {
		t.Fatalf("got %q", got)
	}
}

func TestParseSGR(t *testing.T) {
	tab := NewTable()
	b := NewBuffer(40, 3, tab)
	b.Parse(0, 0, "\x1b[1;31mA\x1b[22;4:3;58:2::1:2:3mB\x1b[0;38;5;200;48;2;9;8;7mC\x1b[m\x1b]8;id=k;https://x.y\x1b\\D\x1b]8;;\x1b\\E\nF", 0)
	want := []Style{
		{Fg: ANSI(1), Attrs: Bold},
		{Fg: ANSI(1), Underline: CurlyUnderline, Ul: RGB(1, 2, 3)},
		{Fg: Index(200), Bg: RGB(9, 8, 7)},
		{Link: tab.Link("https://x.y", "k")},
		{},
	}
	for i, w := range want {
		if got := tab.StyleOf(b.At(i, 0).Style); got != w {
			t.Errorf("cell %d: style %+v, want %+v", i, got, w)
		}
	}
	if b.At(0, 1).Rune != 'F' {
		t.Errorf("newline did not move to the next row")
	}
}

func TestPlaceholder(t *testing.T) {
	b := NewBuffer(4, 1, nil)
	g := string(rune(placeholderRune)) + string(diacritics[3]) + string(diacritics[7]) + string(diacritics[1])
	b.SetString(0, 0, g, 0)
	c := b.At(0, 0)
	if c.Flags != FlagPlaceholder {
		t.Fatalf("flags = %d", c.Flags)
	}
	if r, col, h := c.PlaceholderMarks(); r != 3 || col != 7 || h != 1 {
		t.Fatalf("marks %d %d %d", r, col, h)
	}
	if got := b.String(); got != g {
		t.Fatalf("String() = %q, want %q", got, g)
	}
	if len(b.Tab.clusters) != 0 {
		t.Fatalf("placeholder was interned as a cluster")
	}
}

func TestBlitRemap(t *testing.T) {
	src := NewBuffer(6, 1, nil)
	red := src.Tab.Style(Style{Fg: ANSI(1)})
	src.SetString(0, 0, "a👍🏽日b", red)
	dst := NewBuffer(6, 2, nil)
	dst.Tab.Style(Style{Fg: ANSI(2)})
	src.Blit(dst, 0, 0, Rect{0, 0, 6, 1})
	if got := strings.Split(dst.String(), "\n")[0]; got != "a👍🏽日b" {
		t.Fatalf("got %q", got)
	}
	if st := dst.Tab.StyleOf(dst.At(0, 0).Style); st.Fg != ANSI(1) {
		t.Fatalf("style not remapped: %+v", st)
	}
	src.Blit(dst, 0, 1, Rect{2, 0, 3, 1})
	checkWide(t, dst)
}

func TestEncodeNothingChanged(t *testing.T) {
	b := NewBuffer(20, 5, nil)
	b.SetString(0, 0, "hello", 0)
	e := NewEncoder(DefaultCaps)
	out := e.Encode(nil, b, Cursor{})
	if len(out) == 0 {
		t.Fatal("first frame wrote nothing")
	}
	b.SetString(0, 0, "hello", 0)
	if out := e.Encode(nil, b, Cursor{}); len(out) != 0 {
		t.Fatalf("unchanged frame wrote %q", out)
	}
	b.SetString(4, 0, "!", 0)
	out = e.Encode(nil, b, Cursor{})
	if want := "\x1b[?2026h\b!\x1b[?2026l"; string(out) != want {
		t.Fatalf("one-cell frame wrote %q, want %q", out, want)
	}
}

func TestEncodeAfterReset(t *testing.T) {
	b := NewBuffer(10, 2, nil)
	e := NewEncoder(0)
	e.Encode(nil, b, Cursor{})
	b.Tab.Reset()
	b.Clear()
	if out := e.Encode(nil, b, Cursor{}); !strings.Contains(string(out), "\x1b[2J") {
		t.Fatalf("a table reset did not repaint: %q", out)
	}
}

func TestCache(t *testing.T) {
	tab := NewTable()
	c := NewCache(tab, 1)
	b := NewBuffer(20, 2, tab)
	s := "\x1b[1mbold\x1b[m text"
	if w, h := c.Draw(b, 0, 0, s); w != 9 || h != 1 {
		t.Fatalf("size %d %d", w, h)
	}
	if a := testing.AllocsPerRun(50, func() { c.Draw(b, 0, 0, s) }); a != 0 {
		t.Fatalf("a cached draw allocates %v times", a)
	}
	c.EndFrame()
	c.EndFrame()
	c.EndFrame()
	if c.Len() != 0 {
		t.Fatalf("idle entry kept")
	}
}

func FuzzParse(f *testing.F) {
	f.Add("\x1b[1;38;2;1;2;3mhi\x1b[m 日本 👨‍👩‍👧 é", 3)
	f.Add("\x1b[38:2::1:2:3;4:3mx\x1b]8;;u\x07y", 0)
	f.Fuzz(func(t *testing.T, s string, x int) {
		b := NewBuffer(12, 3, nil)
		b.Parse(x%14-1, 0, s, 0)
		checkWide(t, b)
		e := NewEncoder(DefaultCaps)
		e.Encode(nil, b, Cursor{X: 1, Y: 1, Visible: true})
	})
}

func TestDiffRows(t *testing.T) {
	tab := NewTable()
	a, b := NewBuffer(10, 3, tab), NewBuffer(10, 3, tab)
	b.ClearDirty()
	b.SetString(2, 1, "xy", 0)
	b.SetString(0, 2, " ", 0)
	var got [][3]int
	b.DiffRows(a, func(y, x0, x1 int) { got = append(got, [3]int{y, x0, x1}) })
	if len(got) != 1 || got[0] != [3]int{1, 2, 3} {
		t.Fatalf("got %v", got)
	}
}

func TestParseFoldsAMarkAcrossAnEscape(t *testing.T) {
	b := NewBuffer(6, 1, NewTable())
	b.Parse(0, 0, "a\x1b[31m\u0301b", 0)
	if got := b.Tab.Text(b.At(0, 0)); got != "a\u0301" {
		t.Fatalf("cell 0 is %q, want the mark folded into a", got)
	}
	if got := b.Tab.Text(b.At(1, 0)); got != "b" {
		t.Fatalf("cell 1 is %q, want b", got)
	}
	if st := b.Tab.StyleOf(b.At(0, 0).Style); !st.Fg.IsDefault() {
		t.Fatalf("the folded cell took the style after the escape: %+v", st)
	}
}
