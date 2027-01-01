package kit

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func newTour() *Tour {
	t := &Tour{ID: 900, Steps: []TourStep{
		{Title: "Hello", Text: "This takes less than a minute."},
		{Title: "The left side", Text: "Press `Ctrl+B` and then `|` to split it.", Target: cell.Rect{X: 0, Y: 0, W: 40, H: 29}, Wait: true},
		{Title: "The bar", Text: "It is at the bottom.", Target: cell.Rect{X: 30, Y: 29, W: 20, H: 1}, Around: true, Action: "Practice", ActionKey: "p"},
	}}
	t.Start(t0)
	return t
}

func pageText(f *ui.Frame) {
	for y := range f.Buf.H {
		f.Text(0, y, strings.Repeat("words on it ", 10), f.Style(ui.TextInk, 0), f.Buf.W)
	}
}

func drawTour(f *ui.Frame, t *Tour, now time.Time) (time.Time, bool) {
	f.Begin(now)
	pageText(f)
	t.Draw(f, f.Rect())
	at, _, ok := f.End()
	return at, ok
}

// TestTourKeys goes through a tour with the keyboard.
func TestTourKeys(t *testing.T) {
	tr := newTour()
	if a := tr.Update(ui.Key("x")); a.Kind != ui.Handled {
		t.Fatalf("a letter on a step to read: %v, want handled", a.Kind)
	}
	if a := tr.Update(ui.Key("enter")); a.Kind != ui.Select || tr.At != 1 {
		t.Fatalf("enter: %v at %d", a.Kind, tr.At)
	}
	if a := tr.Update(ui.Key("x")); a.Used() {
		t.Fatalf("a step to do kept the key: %v", a.Kind)
	}
	tr.Update(ui.Key("left"))
	if tr.At != 0 {
		t.Fatalf("left: at %d", tr.At)
	}
	tr.Update(ui.Key("enter"))
	tr.Update(ui.Key("right"))
	if a := tr.Update(ui.Key("p")); a.Kind != ui.Activate || a.Index != 2 || a.Text != "Practice" {
		t.Fatalf("action key: %+v", a)
	}
	if a := tr.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 3 {
		t.Fatalf("enter on the last step: %+v", a)
	}
	if a := tr.Update(ui.Key("esc")); a.Kind != ui.Dismiss {
		t.Fatalf("esc: %v", a.Kind)
	}
}

// TestTourMouse clicks Next, Back, a dot, the target and Skip.
func TestTourMouse(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	tr := newTour()
	now := t0.Add(time.Second)
	drawTour(f, tr, now)
	click := func(r cell.Rect) ui.Action {
		t.Helper()
		if r.Empty() {
			t.Fatalf("nothing to click:\n%s", screen(f))
		}
		a := tr.Update(press(r.X, r.Y))
		drawTour(f, tr, now)
		return a
	}
	click(tr.hits[tourIDNext])
	if tr.At != 1 {
		t.Fatalf("Next: at %d", tr.At)
	}
	if a := tr.Update(press(5, 5)); a.Used() {
		t.Fatalf("a click on the target of a step to do stayed in the tour: %v", a.Kind)
	}
	if a := tr.Update(press(99, 1)); a.Kind != ui.Handled {
		t.Fatalf("a click on the dimmed screen: %v", a.Kind)
	}
	click(tr.hits[tourIDBack])
	if tr.At != 0 {
		t.Fatalf("Back: at %d", tr.At)
	}
	click(tr.dots[2])
	if tr.At != 2 {
		t.Fatalf("dot: at %d", tr.At)
	}
	if !tr.hits[tourIDSkip].Empty() {
		t.Fatalf("the last step still offers to skip the rest:\n%s", screen(f))
	}
	click(tr.dots[1])
	if a := click(tr.hits[tourIDSkip]); a.Kind != ui.Dismiss {
		t.Fatalf("Skip: %v", a.Kind)
	}
}

// TestTourCardKeepsClear holds the card inside the screen and off the target,
// for targets in every place where a card fits beside them.
func TestTourCardKeepsClear(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.NoColor} {
		for _, size := range [][2]int{{80, 24}, {120, 40}, {61, 18}, {200, 50}} {
			w, h := size[0], size[1]
			f := overlayFrame(d)
			f.Motion = motion.Off
			f.Buf.Resize(w, h)
			for _, tw := range []int{1, 8, w / 3, w} {
				for _, th := range []int{1, 5, h / 3, h} {
					for x := 0; x+tw <= w; x += max((w-tw)/3, 1) {
						for y := 0; y+th <= h; y += max((h-th)/3, 1) {
							tr := newTour()
							tr.Steps[1].Target = cell.Rect{X: x, Y: y, W: tw, H: th}
							tr.Go(1)
							drawTour(f, tr, t0.Add(time.Second))
							ex, ey := tr.edge(f)
							c := tr.Rect()
							box := cell.Rect{X: c.X - ex, Y: c.Y - ey, W: c.W + 2*ex, H: c.H + 2*ey}
							if box.Intersect(f.Rect()) != box {
								t.Fatalf("%dx%d: card %+v leaves the screen, target %+v", w, h, box, tr.target)
							}
							room := x >= box.W+2 || w-x-tw >= box.W+2 || y >= box.H || h-y-th >= box.H
							if room && !box.Intersect(tr.target).Empty() {
								t.Fatalf("%dx%d: card %+v covers target %+v", w, h, box, tr.target)
							}
							if _, n := f.Spills(); n > 0 {
								t.Fatalf("%dx%d: %d cells drawn outside, target %+v", w, h, n, tr.target)
							}
						}
					}
				}
			}
		}
	}
}

// TestTourSmall draws a strip on a small screen and nothing on a smaller one.
func TestTourSmall(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	f.Buf.Resize(40, 12)
	tr := newTour()
	tr.Go(2)
	tr.Steps[2].Target = cell.Rect{X: 5, Y: 11, W: 20, H: 1}
	drawTour(f, tr, t0.Add(time.Second))
	if r := tr.Rect(); r.W != 40 || r.Y > 2 || !strings.Contains(screen(f), "The bar") {
		t.Fatalf("strip at %+v:\n%s", r, screen(f))
	}
	f.Buf.Resize(29, 9)
	drawTour(f, tr, t0.Add(time.Second))
	if tr.Fits(29, 9) || strings.Contains(screen(f), "The bar") {
		t.Fatalf("a tour on a screen with no room:\n%s", screen(f))
	}
}

// TestTourRestsAndGlides wants frames only while the light moves, a light
// that turns from where it is, and no glide with less motion.
func TestTourRestsAndGlides(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Full
	tr := newTour()
	now := t0.Add(time.Second)
	tr.Go(1)
	if _, ok := drawTour(f, tr, now); ok {
		t.Fatal("the first light has nothing to glide from")
	}
	if _, ok := drawTour(f, tr, now.Add(time.Hour)); ok {
		t.Fatal("a tour at rest asks for a frame")
	}
	tr.Go(2)
	drawTour(f, tr, now)
	mid := now.Add(60 * time.Millisecond)
	if _, ok := drawTour(f, tr, mid); !ok {
		t.Fatal("the light does not move")
	}
	at := tr.lit.at(mid)
	if at == tr.lit.from || at == tr.lit.to {
		t.Fatalf("the light jumped to %+v", at)
	}
	tr.Go(1)
	drawTour(f, tr, mid)
	if got := tr.lit.at(mid); got != at {
		t.Fatalf("turned from %+v, want %+v", got, at)
	}
	f.Motion = motion.Off
	tr.Go(2)
	if _, ok := drawTour(f, tr, mid); ok || tr.lit.at(mid) != tr.lit.to {
		t.Fatal("the light glides with motion off")
	}
}

// TestTourDid shows a check, waits a moment and goes on.
func TestTourDid(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	tr := newTour()
	tr.Go(1)
	now := t0.Add(time.Second)
	tr.Did(now)
	at, ok := drawTour(f, tr, now)
	if !ok || !strings.Contains(screen(f), "✓") {
		t.Fatalf("no check:\n%s", screen(f))
	}
	if a := tr.Advance(now); a.Used() {
		t.Fatal("went on at once")
	}
	if a := tr.Advance(at); a.Kind != ui.Select || tr.At != 2 {
		t.Fatalf("after the pause: %v at %d", a.Kind, tr.At)
	}
}

// TestTourWithoutColour carries the light by bold lines and faint text.
func TestTourWithoutColour(t *testing.T) {
	f := overlayFrame(token.NoColor)
	f.Motion = motion.Off
	tr := newTour()
	tr.Go(1)
	drawTour(f, tr, t0.Add(time.Second))
	st := func(x, y int) cell.Style { return f.Buf.Tab.StyleOf(f.Buf.At(x, y).Style) }
	if c := f.Buf.At(0, 0); c.Rune != '┏' || st(0, 0).Attrs&cell.Bold == 0 {
		t.Fatalf("corner %q", rune(c.Rune))
	}
	if st(5, 5).Attrs&cell.Faint != 0 || st(90, 1).Attrs&cell.Faint == 0 {
		t.Fatal("the target is faint, or the rest is not")
	}
}

// TestTourInPlainLetters draws no box or dot from Unicode with a glyph set of
// an app that has only ASCII in it.
func TestTourInPlainLetters(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	g := ui.ASCIIGlyphs
	f.Glyph = &g
	tr := newTour()
	tr.Go(1)
	drawTour(f, tr, t0.Add(time.Second))
	if s := screen(f); strings.ContainsAny(s, "┏━┃●○◀▶▲▼↵←") {
		t.Errorf("Unicode on an ASCII screen:\n%s", s)
	}
}

// TestTourCaret is on the first letter of the title.
func TestTourCaret(t *testing.T) {
	for _, strip := range []bool{false, true} {
		f := overlayFrame(token.TrueColor)
		f.Motion = motion.Off
		tr := newTour()
		tr.Go(1)
		if strip {
			tr.Steps[1].Target, tr.Steps[1].Panel = cell.Rect{X: 5, Y: 2, W: 90, H: 27}, true
		}
		drawTour(f, tr, t0.Add(time.Second))
		x, y := tr.Caret()
		if c := rune(f.Buf.At(x, y).Rune); c != 'T' || tr.strip != strip {
			t.Errorf("strip %v: the caret is on %q:\n%s", tr.strip, c, screen(f))
		}
	}
}

// TestTourKeepsGround leaves the default background of a dimmed cell alone.
func TestTourKeepsGround(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	f.Begin(t0)
	red := f.Buf.Tab.Style(cell.Style{Fg: cell.RGB(255, 0, 0)})
	f.Buf.Set(90, 2, cell.Cell{Rune: 'x', Width: 1, Style: red})
	tr := newTour()
	tr.Draw(f, f.Rect())
	got := f.Buf.Tab.StyleOf(f.Buf.At(90, 2).Style)
	if got.Bg != cell.Default || got.Fg == cell.RGB(255, 0, 0) {
		t.Fatalf("dimmed cell %+v", got)
	}
}

// TestTourRingStopsABand holds the border to the plain ground. The band of a
// selected row under it showed on both sides of the line and cut it.
func TestTourRingStopsABand(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	f.Begin(t0)
	band := f.Buf.Tab.Style(cell.Style{Bg: cell.RGB(60, 60, 90)})
	for x := range f.Buf.W {
		f.Buf.Set(x, 5, cell.Cell{Rune: ' ', Width: 1, Style: band})
	}
	tr := newTour()
	tr.Go(1)
	tr.Draw(f, f.Rect())
	for _, x := range []int{0, 39} {
		c := f.Buf.At(x, 5)
		if bg := f.Buf.Tab.StyleOf(c.Style).Bg; c.Rune != '┃' || bg != cell.Default {
			t.Errorf("column %d: %q on %v, want the border on the plain ground", x, rune(c.Rune), bg)
		}
	}
	if bg := f.Buf.Tab.StyleOf(f.Buf.At(20, 5).Style).Bg; bg == cell.Default {
		t.Error("the band inside the border is gone")
	}
}

// TestTourWarmFrameDoesNotAllocate draws a tour at rest.
func TestTourWarmFrameDoesNotAllocate(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	tr := newTour()
	tr.Go(1)
	now := t0.Add(time.Second)
	draw := func() {
		f.Begin(now)
		f.Fill(f.Rect(), f.Style(ui.Surface, 0))
		tr.Draw(f, f.Rect())
		f.End()
	}
	for range 3 {
		draw()
	}
	if n := testing.AllocsPerRun(20, draw); n > 0 {
		t.Fatalf("%v allocations", n)
	}
}

// TestTourCardGetsNarrow puts a tall target in the right half of the screen,
// with a little less room beside it than the card likes.
func TestTourCardGetsNarrow(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	f.Buf.Resize(100, 34)
	tr := newTour()
	tr.Steps[1].Target = cell.Rect{X: 46, Y: 0, W: 54, H: 34}
	tr.Go(1)
	drawTour(f, tr, t0.Add(time.Second))
	if c := tr.Rect(); c.X < 1 || c.X+c.W >= 46 || c.W < tourNarrow {
		t.Fatalf("the card is at %+v, not in the 46 columns beside the target:\n%s", c, screen(f))
	}
}

// TestTourNote shows the quiet line under the text of a full card, and in a
// strip.
func TestTourNote(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Off
	tr := newTour()
	tr.Steps[0].Note = "It takes one minute."
	drawTour(f, tr, t0.Add(time.Second))
	full := tr.Rect().H
	if !strings.Contains(screen(f), "It takes one minute.") {
		t.Fatalf("no note:\n%s", screen(f))
	}
	tr.Go(1)
	drawTour(f, tr, t0.Add(time.Second))
	if strings.Contains(screen(f), "one minute") || tr.Rect().H >= full {
		t.Fatalf("the note stays on the next card:\n%s", screen(f))
	}
	f.Buf.Resize(40, 12)
	tr.Go(0)
	drawTour(f, tr, t0.Add(time.Second))
	if !strings.Contains(screen(f), "It takes one minute.") {
		t.Fatalf("no note in the strip:\n%s", screen(f))
	}
}

// TestTourPanel keeps the card off a floating panel, and draws no border on
// the panel.
func TestTourPanel(t *testing.T) {
	for _, r := range []cell.Rect{{X: 10, Y: 5, W: 80, H: 20}, {X: 10, Y: 5, W: 80, H: 24}, {X: 15, Y: 8, W: 70, H: 8}} {
		f := overlayFrame(token.TrueColor)
		f.Motion = motion.Off
		f.Buf.Resize(100, 34)
		tr := newTour()
		tr.Go(1)
		tr.Steps[1].Target, tr.Steps[1].Panel = r, true
		drawTour(f, tr, t0.Add(time.Second))
		ex, ey := tr.edge(f)
		c := tr.Rect()
		box := cell.Rect{X: c.X - ex, Y: c.Y - ey, W: c.W + 2*ex, H: c.H + 2*ey}
		if !box.Intersect(r).Empty() || box.Intersect(f.Rect()) != box {
			t.Errorf("card %+v on panel %+v:\n%s", box, r, screen(f))
		}
		if strings.Contains(screen(f), "┏") {
			t.Errorf("a border on the panel:\n%s", screen(f))
		}
	}
}

func TestTourCornerLeavesFocusVisible(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 34}} {
		f := overlayFrame(token.TrueColor)
		f.Motion = motion.Off
		f.Buf.Resize(size[0], size[1])
		for _, x := range []int{1, size[0] - 2} {
			for _, y := range []int{1, size[1] - 2} {
				tr := newTour()
				tr.Go(1)
				s := &tr.Steps[1]
				s.Target = f.Rect()
				s.Focus = cell.Rect{X: x, Y: y, W: 1, H: 1}
				drawTour(f, tr, t0.Add(time.Second))
				card := tr.Rect()
				if (card.X < size[0]/2) == (x < size[0]/2) || (card.Y < size[1]/2) == (y < size[1]/2) {
					t.Errorf("card %v, focus %v", card, s.Focus)
				}
				lit := tr.lit.to.Intersect(s.Target)
				ex, ey := tr.edge(f)
				obscured := lit.Intersect(cell.Rect{X: card.X - ex, Y: card.Y - ey, W: card.W + 2*ex, H: card.H + 2*ey})
				if 5*(lit.W*lit.H-obscured.W*obscured.H) < 3*s.Target.W*s.Target.H {
					t.Errorf("light %v card %v", lit, card)
				}
			}
		}
	}
}
