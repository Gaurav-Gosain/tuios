package ui

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

func fitted(t testing.TB, d token.Depth) *token.Fitted {
	t.Helper()
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")})
	return th.Fit(d)
}

func TestSlotFallsBackUpTheName(t *testing.T) {
	parent := DefineSlot("test.fallback", Spec{Fg: Faint, Bg: Rest})
	child := SlotOf("test.fallback.child.leaf")
	f := NewFrame(10, 2, fitted(t, token.TrueColor))
	f.Begin(time.Now())
	if a, b := f.Buf.Tab.StyleOf(f.Style(parent, 0)), f.Buf.Tab.StyleOf(f.Style(child, 0)); a != b {
		t.Fatalf("child %+v, want the parent's %+v", b, a)
	}
	if got := child.Name(); got != "test.fallback.child.leaf" {
		t.Fatalf("Name = %q", got)
	}
}

func TestStyleFollowsContext(t *testing.T) {
	f := NewFrame(10, 2, fitted(t, token.TrueColor))
	f.Begin(time.Now())
	rest := f.Style(Surface, 0)
	prev := f.On(token.Surface, token.Selected|token.Focused)
	sel := f.Style(Surface, 0)
	f.Restore(prev)
	if rest == sel {
		t.Fatal("a selected surface resolved to the rest style")
	}
	if got := f.Style(Surface, 0); got != rest {
		t.Fatalf("Restore did not put the context back: %d, want %d", got, rest)
	}
	want := cell.Color(f.Theme.Fill(token.Surface, token.Selected|token.Focused).Bg)
	if bg := f.Buf.Tab.StyleOf(sel).Bg; bg != want {
		t.Fatalf("selected bg %x, want %x", bg, want)
	}
}

func TestTextWidths(t *testing.T) {
	f := NewFrame(12, 1, fitted(t, token.TrueColor))
	f.Begin(time.Now())
	if n := f.Text(0, 0, "a日b", 0, 12); n != 4 {
		t.Fatalf("Text wrote %d cells, want 4", n)
	}
	if n := f.Text(0, 0, "日日日", 0, 5); n != 4 {
		t.Fatalf("a wide character that does not fit is written: %d cells", n)
	}
	f.Buf.Clear()
	if n := f.TextCut(0, 0, "focus-ring-when", 0, 8); n != 8 || !strings.HasSuffix(f.Buf.String(), "…") {
		t.Fatalf("TextCut = %d %q", n, f.Buf.String())
	}
	f.Buf.Clear()
	f.TextR(12, 0, "12:40", 0)
	if got := f.Buf.String(); got != "       12:40" {
		t.Fatalf("TextR = %q", got)
	}
}

func TestFlatInvertsInk(t *testing.T) {
	s := DefineSlot("test.inverted", Spec{Fg: Rest, Bg: Ink})
	f := NewFrame(4, 1, fitted(t, token.Color16))
	f.Begin(time.Now())
	if st := f.Buf.Tab.StyleOf(f.Style(s, 0)); st.Attrs&cell.Reverse == 0 {
		t.Fatalf("an ink ground at 16 colours is %+v, want reverse video", st)
	}
}

func TestEffectsKeepText(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16, token.NoColor} {
		f := NewFrame(20, 4, fitted(t, d))
		f.Begin(time.Now())
		f.FillSlot(f.Rect(), Surface, 0)
		f.Text(1, 1, "behind", f.Style(TextInk, 0), 10)
		before := f.Buf.String()
		f.Scrim(f.Rect())
		f.Fade(cell.Rect{X: 0, Y: 1, W: 20, H: 1}, 0.5)
		if f.Buf.String() != before {
			t.Fatalf("%v: an effect changed the text", d)
		}
		f.Shadow(cell.Rect{X: 2, Y: 0, W: 6, H: 2})
		f.Lips(cell.Rect{X: 2, Y: 1, W: 6, H: 1}, token.Raised)
	}
}

// A warm frame draws without allocating: styles, effects and text all come
// from caches filled on the first draw.
func TestWarmFrameDoesNotAllocate(t *testing.T) {
	f := NewFrame(80, 24, fitted(t, token.Color256))
	now := time.Now()
	draw := func() {
		f.Begin(now)
		f.FillSlot(f.Rect(), Surface, 0)
		p := f.On(token.Surface, token.Selected)
		f.Text(2, 2, "selected row 日本", f.Style(TextStrong, 0), 40)
		f.TextCut(2, 3, "a label that is far too long to fit", f.Style(TextMuted, token.Hover), 12)
		f.Restore(p)
		f.Lips(cell.Rect{X: 10, Y: 6, W: 20, H: 4}, token.Overlay)
		f.Shadow(cell.Rect{X: 10, Y: 6, W: 20, H: 4})
		f.Scrim(cell.Rect{X: 0, Y: 12, W: 80, H: 6})
		f.Fade(cell.Rect{X: 0, Y: 20, W: 80, H: 1}, 0.25)
		l := f.Layer(cell.Rect{X: 40, Y: 2, W: 30, H: 8})
		f.FillSlot(cell.Rect{X: 41, Y: 3, W: 28, H: 6}, Surface, token.Hover)
		f.Text(42, 4, "fading card", f.Style(TextStrong, 0), 20)
		f.Blend(l, 0.4)
		f.End()
	}
	draw()
	if n := testing.AllocsPerRun(50, draw); n != 0 {
		t.Fatalf("a warm frame allocates %v times", n)
	}
}

func BenchmarkFrameDraw(b *testing.B) {
	f := NewFrame(132, 40, fitted(b, token.TrueColor))
	now := time.Now()
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(now)
		f.FillSlot(f.Rect(), Surface, 0)
		for y := 2; y < 38; y++ {
			f.Text(2, y, "a row of text in the surface", f.Style(TextInk, 0), 60)
			f.TextR(130, y, "12:40", f.Style(TextFaint, 0))
		}
		f.Scrim(f.Rect())
		f.End()
	}
}

// TestBeginResetsAFullStyleTable fills the style table past the budget and
// checks that the next Begin starts a new generation with a small table.
func TestBeginResetsAFullStyleTable(t *testing.T) {
	f := NewFrame(4, 1, fitted(t, token.TrueColor))
	f.Begin(time.Unix(0, 0))
	for i := range StyleBudget + 10 {
		f.Buf.Tab.Style(cell.Style{Fg: cell.RGB(uint8(i), uint8(i>>8), 1)})
	}
	f.End()
	gen := f.Buf.Tab.Gen()
	f.Begin(time.Unix(1, 0))
	if f.Buf.Tab.Gen() == gen {
		t.Fatal("Begin kept a table past the style budget")
	}
	if n := f.Buf.Tab.Styles(); n > 64 {
		t.Fatalf("the table holds %d styles after Begin, want a fresh table", n)
	}
	f.Begin(time.Unix(2, 0))
	if f.Buf.Tab.Gen() != gen+1 {
		t.Fatal("Begin reset a table inside the budget")
	}
}

func TestFrameSparseStyles(t *testing.T) {
	f := NewFrame(8, 2, fitted(t, token.TrueColor))
	f.Begin(time.Unix(0, 0))
	slot := DefineSlot("test.sparse", Spec{Fg: Ink, Bg: Fill}).Tone(Accent)
	want := f.Style(slot, token.Focused)
	clear(f.styleFast[:])
	if got := f.Style(slot, token.Focused); got != want || len(f.cache) != 1 {
		t.Fatalf("got style %d with %d entries, want %d with one entry", got, len(f.cache), want)
	}
}
