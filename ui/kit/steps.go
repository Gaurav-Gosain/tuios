package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
)

var (
	stepDone    = ui.DefineSlot("steps.done", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	stepTodo    = ui.DefineSlot("steps.todo", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	stepLabel   = ui.DefineSlot("steps.label", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	stepHover   = ui.DefineSlot("steps.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Line: cell.SingleUnderline})
	stepCurrent = ui.DefineSlot("steps.current", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	stepLine    = ui.DefineSlot("steps.line", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
)

// Steps draws the steps of a flow, joined by a line: a check for each done
// step, a ring for the current one and a circle for each step still to
// come, with the labels under the marks. When At moves, the line fills or
// empties over a short tween. On a narrow rect it draws one row: the marks,
// the current label and the count.
type Steps struct {
	// ID, when set, makes done steps links. Update reports Select, with
	// the step in Index, for a click on one.
	ID    hit.ID
	Items []string
	At    int
	Name  string

	fill  motion.Tween
	shown int
	init  bool
	hits  []cell.Rect
}

// Update reports Select for a click on a done step.
func (s *Steps) Update(ev ui.Event) ui.Action {
	if ev.Kind != ui.MouseEvent || s.ID == 0 {
		return ui.Action{}
	}
	m := ev.Mouse
	if m.Action != ui.Press || m.Button != ui.Left {
		return ui.Action{}
	}
	for i, r := range s.hits {
		if i < s.At && inside(r, m.X, m.Y) {
			return ui.Action{Kind: ui.Select, Index: i}
		}
	}
	return ui.Action{}
}

func (s *Steps) marks(f *ui.Frame) (done, now, todo rune) {
	if f.Glyph == &ui.ASCIIGlyphs {
		return '*', '@', 'o'
	}
	return '\uf058', '\uf192', '\uf10c'
}

func (s *Steps) progress(f *ui.Frame) float64 {
	if !s.init {
		s.init, s.shown = true, s.At
		s.fill = motion.Tween{From: float64(s.At), To: float64(s.At)}
	}
	if s.At != s.shown {
		s.fill = motion.Tween{From: s.fill.At(f.Now), To: float64(s.At), Start: f.Now,
			Dur: f.Motion.Dur(motion.Slow), Ease: motion.InOutCubic}
		s.shown = s.At
	}
	if at, ok := s.fill.Next(f.Now); ok {
		f.Wake(at)
	}
	return s.fill.At(f.Now)
}

// Height is the rows Draw uses: the marks and the lines, and the labels
// under them.
func (s *Steps) Height() int { return 2 }

// Draw draws the steps in the top two rows of r. Each step gets an equal
// column, with its mark over its label.
func (s *Steps) Draw(f *ui.Frame, r cell.Rect) {
	n := len(s.Items)
	s.hits = s.hits[:0]
	if n == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	s.At = max(min(s.At, n), 0)
	v := s.progress(f)
	done, now, todo := s.marks(f)
	cw := r.W / n
	if cw < 6 || r.H < 2 {
		s.compact(f, r, done, now, todo)
		return
	}
	ls := f.Style(stepLine, 0)
	ds := f.Style(stepDone, 0)
	mx := func(i int) int { return r.X + i*cw + cw/2 }
	for i := 0; i < n-1; i++ {
		a, b := mx(i)+2, mx(i+1)-2
		lw := b - a + 1
		on := int(float64(lw)*max(min(v-float64(i), 1), 0) + 0.5)
		for k := range lw {
			st := ls
			if k < on {
				st = ds
			}
			f.Set(a+k, r.Y, f.Glyph.Frame[4], st)
		}
	}
	for i, it := range s.Items {
		mark, ms, ts := todo, f.Style(stepTodo, 0), f.Style(stepTodo, 0)
		switch {
		case i < s.At:
			mark, ms, ts = done, ds, f.Style(stepLabel, 0)
			if s.ID != 0 && f.Hovered(s.ID.Sub(i)) {
				ts = f.Style(stepHover, 0)
			}
		case i == s.At:
			mark, ms, ts = now, ds, f.Style(stepCurrent, 0)
		}
		x := mx(i)
		f.Set(x, r.Y, mark, ms)
		lw := min(ui.Width(it), cw-1)
		lx := x - lw/2
		f.TextCut(lx, r.Y+1, it, ts, lw)
		hr := cell.Rect{X: r.X + i*cw, Y: r.Y, W: cw, H: 2}
		s.hits = append(s.hits, hr)
		if s.ID != 0 && i < s.At {
			f.Region(hit.Region{Rect: hr, ID: s.ID.Sub(i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		}
	}
	s.report(f, r)
}

func (s *Steps) compact(f *ui.Frame, r cell.Rect, done, now, todo rune) {
	x := r.X
	for i := range s.Items {
		if x >= r.X+r.W {
			break
		}
		mark, st := todo, f.Style(stepTodo, 0)
		switch {
		case i < s.At:
			mark, st = done, f.Style(stepDone, 0)
		case i == s.At:
			mark, st = now, f.Style(stepDone, 0)
		}
		s.hits = append(s.hits, cell.Rect{X: x, Y: r.Y, W: 1, H: 1})
		f.Set(x, r.Y, mark, st)
		x += 2
	}
	if s.At < len(s.Items) {
		x += f.TextCut(x+1, r.Y, s.Items[s.At], f.Style(stepCurrent, 0), r.X+r.W-x-1) + 1
	}
	a := intText(min(s.At+1, len(s.Items)))
	b := intText(len(s.Items))
	rem := r.X + r.W - x - 1
	st := f.Style(stepTodo, 0)
	if len(a)+4+len(b) <= rem {
		tx := x + 1
		tx += f.Text(tx, r.Y, a, st, rem)
		tx += f.Text(tx, r.Y, " of ", st, r.X+r.W-tx)
		f.Text(tx, r.Y, b, st, r.X+r.W-tx)
	} else {
		f.TextCut(x+1, r.Y, a+" of "+b, st, rem)
	}
	s.report(f, r)
}

func (s *Steps) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: s.ID, Name: s.Name, Kind: "steps", Label: s.Name, Rect: r, Total: len(s.Items), Cursor: s.At}
	if s.At < len(s.Items) {
		nd.Value = s.Items[s.At]
	}
	f.Report(&nd)
}
