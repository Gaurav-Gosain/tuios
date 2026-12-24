package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/layout/anchor"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	tipSlot = ui.DefineSlot("tooltip", ui.Spec{Bg: ui.Ink, Fg: ui.Ink})
	tipNote = ui.DefineSlot("tooltip.note", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
)

func tipOn(f *ui.Frame) (uint16, func()) {
	if f.Flat() || f.Look == (token.Look{}) {
		return f.Style(tipSlot, 0), func() {}
	}
	prev := f.On(token.Overlay, 0)
	return f.Style(tipNote, 0), func() { f.Restore(prev) }
}

// TipDelay is how long the pointer rests on a thing before its tooltip
// shows.
const TipDelay = 400 * time.Millisecond

const tipMax = 48

// Tooltip draws text in a small inverted note beside anchor, placed where it
// hides the least, and returns where it drew. Text longer than 48 cells is
// cut. It is never drawn over avoid, which is usually the pointer cell.
func Tooltip(f *ui.Frame, at cell.Rect, text string, avoid cell.Rect) cell.Rect {
	w := min(ui.Width(text), tipMax) + 2
	r, _ := anchor.Fit(anchor.Spec{Anchor: at, W: w, H: 1, Bounds: f.Rect(), Prefer: anchor.Tip, Avoid: avoid}, tipPlane(f))
	st, done := tipOn(f)
	f.Fill(r, st)
	f.TextCut(r.X+1, r.Y, text, st, w-2)
	done()
	return r
}

// Unfold draws the whole of a cut text in place: from the start of at, on
// its row, in the tooltip note. Use it when the pointer rests on text that
// was cut with an ellipsis.
func Unfold(f *ui.Frame, at cell.Rect, text string) cell.Rect {
	w := min(ui.Width(text), f.Buf.W-2) + 2
	r := cell.Rect{X: at.X - 1, Y: at.Y, W: w, H: 1}
	if over := r.X + r.W - f.Buf.W; over > 0 {
		r.X -= over
	}
	r.X = max(r.X, 0)
	st, done := tipOn(f)
	f.Fill(r, st)
	f.TextCut(r.X+1, r.Y, text, st, w-2)
	done()
	return r
}

type tipCells struct {
	buf  *cell.Buffer
	hits *hit.Map
}

func (c tipCells) Cost(x, y int) int {
	return anchor.Cells{Buf: c.buf, Clickable: c.clickable}.Cost(x, y)
}

func (c tipCells) clickable(x, y int) bool { return c.hits != nil && c.hits.Covered(x, y) }

func tipPlane(f *ui.Frame) tipCells { return tipCells{f.Buf, f.Hits} }

// Tip shows a tooltip after the pointer rests on one thing for TipDelay,
// and fades it in and out. Keep one Tip in the model. Call Point on every
// pointer move with the region under the pointer, and Draw at the end of
// each draw with the rect and text of that region.
type Tip struct {
	target hit.ID
	since  time.Time
	x, y   int
	p      motion.Presence
	last   time.Time
	text   string
	rect   cell.Rect
	lines  [4]string
	nline  int
}

// Point records the pointer at x, y over region id, at now. Id 0 means the
// pointer is over nothing that has a tooltip.
func (t *Tip) Point(now time.Time, id hit.ID, x, y int) {
	t.x, t.y = x, y
	if id == t.target {
		return
	}
	t.target, t.since = id, now
	if t.p.Dur == 0 {
		t.p = motion.PopoverSpan.Presence()
	}
	t.p.Hide(now)
}

// Target is the region the tooltip belongs to.
func (t *Tip) Target() hit.ID { return t.target }

// Draw draws the tooltip for the region under the pointer, when it has
// rested there long enough. at is the region's rect.
func (t *Tip) Draw(f *ui.Frame, at cell.Rect, text string) {
	t.last = f.Now
	if t.target == 0 {
		if !t.p.Visible(f.Now) {
			return
		}
	}
	due := t.since.Add(TipDelay)
	if t.target != 0 && f.Now.Before(due) {
		f.Wake(due)
		return
	}
	if t.target != 0 && !t.p.Shown(f.Now) && !t.p.Visible(f.Now) {
		t.p.Show(due)
	}
	if next, ok := t.p.Next(f.Now); ok {
		f.Wake(next)
	}
	if !t.p.Visible(f.Now) || (f.Motion == motion.Off && !t.p.Shown(f.Now)) {
		return
	}
	alpha := f.Motion.Fade(t.p.Value(f.Now))
	if t.text != text {
		t.text, t.nline = text, 0
		for _, l := range cellstr.Wrap(text, tipMax, cellstr.WrapOptions{}) {
			if t.nline == len(t.lines) {
				break
			}
			t.lines[t.nline] = l
			t.nline++
		}
	}
	w := 0
	for _, l := range t.lines[:t.nline] {
		w = max(w, ui.Width(l))
	}
	w += 2
	r, _ := anchor.Fit(anchor.Spec{Anchor: at, W: w, H: t.nline, Bounds: f.Rect(), Prefer: anchor.Tip, Avoid: cell.Rect{X: t.x, Y: t.y, W: 1, H: 1}}, tipPlane(f))
	t.rect = r
	st, done := tipOn(f)
	defer done()
	var under ui.Layer
	if alpha < 1 {
		under = f.Layer(r)
	}
	f.Fill(r, st)
	for i, l := range t.lines[:t.nline] {
		f.Text(r.X+1, r.Y+i, l, st, w-2)
	}
	if alpha < 1 {
		f.Blend(under, alpha)
	}
}
