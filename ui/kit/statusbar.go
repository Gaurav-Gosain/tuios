package kit

import (
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	statusBar    = ui.DefineSlot("statusbar", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	statusStrong = ui.DefineSlot("statusbar.text", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	statusKey    = ui.DefineSlot("statusbar.key", ui.Spec{Bg: ui.Step, Fg: ui.Ink})
	statusDot    = ui.DefineSlot("statusbar.dot", ui.Spec{Bg: ui.Fill, Fg: ui.Mark})
	statusPill   = ui.DefineSlot("statusbar.pill", ui.Spec{Bg: ui.Solid, Fg: ui.OnSolid, Tone: ui.Accent})
	statusCap    = ui.DefineSlot("statusbar.pill.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Solid, Tone: ui.Accent})
)

// StatusItem is one item of a status bar.
type StatusItem struct {
	// Text is the label.
	Text string
	// Short replaces Text when space runs out, before the item drops.
	Short string
	// Key draws a key chip before the label: a hint.
	Key string
	// Dot draws a status dot in Tone before the label.
	Dot bool
	// Pill draws the label as a solid pill in Tone, such as the session.
	Pill bool
	// Tone colours the dot or the pill. Neutral is the accent for a pill.
	Tone ui.Tone
	// Strong draws the label in body ink instead of muted.
	Strong bool
	// Priority decides what stays: when the bar is too narrow, the lowest
	// priority item shortens, then drops.
	Priority int
	// Click makes the item a button: a click returns Activate.
	Click bool
}

// StatusBar is a one-row bar with left, center and right groups. Items
// collapse by priority when the row is too narrow.
type StatusBar struct {
	Left, Center, Right []StatusItem
	// ID names the bar in the hit map. Set it once.
	ID hit.ID

	state []uint8
	xs    []int
	ws    []int
	row   cell.Rect
}

const statusGap = 2

func (s *StatusBar) item(i int) *StatusItem {
	switch {
	case i < len(s.Left):
		return &s.Left[i]
	case i < len(s.Left)+len(s.Center):
		return &s.Center[i-len(s.Left)]
	}
	return &s.Right[i-len(s.Left)-len(s.Center)]
}

func (s *StatusBar) label(it *StatusItem, st uint8) string {
	if st == 1 && it.Short != "" {
		return it.Short
	}
	return it.Text
}

func (s *StatusBar) width(it *StatusItem, st uint8) int {
	if st == 2 {
		return 0
	}
	w := cellstr.Width(s.label(it, st))
	switch {
	case it.Pill:
		w += 4
	case it.Key != "":
		w += cellstr.Width(it.Key) + 2
		if w > cellstr.Width(it.Key)+2 {
			w++
		}
	case it.Dot:
		w += 2
	}
	return w
}

func (s *StatusBar) group(lo, hi int) int {
	w, n := 0, 0
	for i := lo; i < hi; i++ {
		if s.ws[i] > 0 {
			if n > 0 {
				w += statusGap
			}
			w += s.ws[i]
			n++
		}
	}
	return w
}

// Draw draws the bar on the first row of r.
func (s *StatusBar) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	if r.Empty() {
		return
	}
	s.row = r
	nl, nc := len(s.Left), len(s.Center)
	n := nl + nc + len(s.Right)
	if cap(s.state) < n {
		s.state, s.xs, s.ws = make([]uint8, n), make([]int, n), make([]int, n)
	}
	s.state, s.xs, s.ws = s.state[:n], s.xs[:n], s.ws[:n]
	for i := range n {
		s.state[i] = 0
		s.ws[i] = s.width(s.item(i), 0)
	}
	avail := r.W - 2*2
	for {
		l, c, rt := s.group(0, nl), s.group(nl, nl+nc), s.group(nl+nc, n)
		need := l + rt
		if c > 0 {
			need = max(l, rt)*2 + c + 2*statusGap
			if need > avail {
				need = l + c + rt + 2*statusGap
			}
		} else if l > 0 && rt > 0 {
			need += statusGap
		}
		if need <= avail {
			break
		}
		low := -1
		for i := n - 1; i >= 0; i-- {
			if s.state[i] == 2 {
				continue
			}
			if low < 0 || s.item(i).Priority < s.item(low).Priority {
				low = i
			}
		}
		if low < 0 {
			break
		}
		it := s.item(low)
		if s.state[low] == 0 && it.Short != "" && cellstr.Width(it.Short) < cellstr.Width(it.Text) {
			s.state[low] = 1
		} else {
			s.state[low] = 2
		}
		s.ws[low] = s.width(it, s.state[low])
	}

	f.Region(hit.Region{Rect: r, ID: s.ID, Kind: hit.Area})
	f.Fill(r, f.Style(statusBar, 0))
	x := r.X + 2
	for i := range nl {
		x = s.draw(f, i, x) + statusGap
	}
	x = r.X + r.W - 2 - s.group(nl+nc, n)
	rightAt := x
	for i := nl + nc; i < n; i++ {
		x = s.draw(f, i, x) + statusGap
	}
	if nc > 0 {
		c := s.group(nl, nl+nc)
		x = r.X + (r.W-c)/2
		lend := r.X + 2 + s.group(0, nl) + statusGap
		if x < lend {
			x = lend
		}
		if x+c > rightAt-statusGap {
			x = rightAt - statusGap - c
		}
		for i := nl; i < nl+nc; i++ {
			x = s.draw(f, i, x) + statusGap
		}
	}
}

func (s *StatusBar) draw(f *ui.Frame, i, x int) int {
	st := s.state[i]
	if st == 2 {
		s.xs[i] = -1
		return x - statusGap
	}
	it := s.item(i)
	s.xs[i] = x
	y := s.row.Y
	w := s.ws[i]
	id := s.ID.Sub(i)
	var state token.State
	if it.Click {
		f.Region(hit.Region{Rect: cell.Rect{X: x, Y: y, W: w, H: 1}, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		if f.Hovered(id) {
			state = token.Hover
		}
	}
	prev := f.On(f.G, f.S|state)
	defer f.Restore(prev)
	label := s.label(it, st)
	g := glyph(f)
	switch {
	case it.Pill:
		tone := it.Tone
		if tone == ui.Neutral {
			tone = ui.Accent
		}
		cp := f.Style(statusCap.Tone(tone), 0)
		ps := f.Style(statusPill.Tone(tone), 0)
		f.Set(x, y, g.capL, cp)
		f.Fill(cell.Rect{X: x + 1, Y: y, W: w - 2, H: 1}, ps)
		f.Text(x+2, y, label, ps, w-4)
		f.Set(x+w-1, y, g.capR, cp)
		return x + w
	case it.Key != "" && HintLookOf(f) == TextKeys:
		kw := cellstr.Width(it.Key)
		f.Text(x, y, it.Key, f.Style(slotHintKey, 0), kw)
		x += kw + 1
		if label == "" {
			return x - 1
		}
	case it.Key != "":
		ks := f.Style(statusKey, 0)
		kw := cellstr.Width(it.Key)
		f.Set(x, y, ' ', ks)
		f.Text(x+1, y, it.Key, ks, kw)
		f.Set(x+1+kw, y, ' ', ks)
		x += kw + 3
		if label == "" {
			return x - 1
		}
	case it.Dot:
		f.Set(x, y, g.dot, f.Style(statusDot.Tone(it.Tone), 0))
		x += 2
	}
	ls := f.Style(statusBar, 0)
	if it.Strong || state&token.Hover != 0 {
		ls = f.Style(statusStrong, 0)
	}
	return x + f.Text(x, y, label, ls, cellstr.Width(label))
}

// Shown reports whether item i (left, then center, then right) was drawn in
// the last frame.
func (s *StatusBar) Shown(i int) bool { return i >= 0 && i < len(s.xs) && s.xs[i] >= 0 }

// Update returns Activate with the item index (left, then center, then
// right) for a click on a clickable item.
func (s *StatusBar) Update(ev ui.Event) ui.Action {
	if ev.Kind != ui.MouseEvent {
		return ui.Action{}
	}
	m := ev.Mouse
	if m.Action != ui.Press || m.Button != ui.Left || !inside(s.row, m.X, m.Y) {
		return ui.Action{}
	}
	for i := range s.xs {
		if s.xs[i] >= 0 && m.X >= s.xs[i] && m.X < s.xs[i]+s.ws[i] && s.item(i).Click {
			return ui.Action{Kind: ui.Activate, Index: i}
		}
	}
	return ui.Action{}
}
