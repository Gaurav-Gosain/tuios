//go:build mygo0

package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type findState struct {
	pane  string
	query string
	last  string
	total int
	at    *termview.Match
	cur   int
	focus bool
}

func (a *App) openFind(r Route) {
	if a.find != nil && a.find.pane == r.key() {
		a.find.focus = true
		return
	}
	a.find = &findState{pane: r.key(), cur: -1, focus: true}
}

func (a *App) closeFind(p Pane) {
	a.find = nil
	if p != nil {
		p.Term().ClearSelection()
	}
}

func (a *App) findStep(p Pane, older bool) {
	f := a.find
	if f == nil {
		return
	}
	t := p.Term()
	ms := t.Find(f.query)
	f.total, f.last = len(ms), f.query
	if len(ms) == 0 {
		f.at, f.cur = nil, -1
		return
	}
	i := -1
	if f.at != nil {
		i = slices.IndexFunc(ms, func(m termview.Match) bool { return m.Row == f.at.Row && m.Col == f.at.Col })
	}
	switch {
	case i < 0 && older:
		i = len(ms) - 1
	case i < 0:
		i = 0
	case older:
		i = (i - 1 + len(ms)) % len(ms)
	default:
		i = (i + 1) % len(ms)
	}
	m := ms[i]
	f.at, f.cur = &m, i
	t.Show(m)
}

func (a *App) findBar(c *ui.Context, s *Style, p Pane) {
	f := a.find
	a.onBack("find", func() { a.closeFind(p) })
	if f.query != f.last {
		f.at, f.cur = nil, -1
		f.total, f.last = len(p.Term().Find(f.query)), f.query
	}
	ui.Row(c.Key("findbar")).Margin(0, 12, 8, 12).Height(48).Radius(24).Background(s.Well).Padding(0, 4, 0, 16).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		Icon(c, "search", 18, s.Text3)
		in := ui.TextInput(c.Key("find"), &f.query).Placeholder("Find in pane").PlaceholderColor(s.Text3).Padding(0).
			Font(UIFont).FontSize(16).TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).
			ReturnKey(ui.ReturnSearch).Autocorrect(false).Capitalize(ui.CapitalizeNone).Grow(1).Basis(0)
		if f.focus {
			f.focus = false
			in.Focus()
		}
		if in.Submitted() {
			a.findStep(p, true)
		}
		if word := findCount(f); word != "" {
			s.Txt(c, word, s.Type.Meta, s.Text3).FontFeatures("tnum").SingleLine().Padding(0, 4)
		}
		if s.IconButton(c.Key("older"), "chevron-up", "Previous match", 48, false).Clicked() {
			a.findStep(p, true)
		}
		if s.IconButton(c.Key("newer"), "chevron-down", "Next match", 48, false).Clicked() {
			a.findStep(p, false)
		}
		if s.IconButton(c.Key("close"), "x", "Close the search", 48, false).Clicked() {
			a.closeFind(p)
		}
	})
}

func findCount(f *findState) string {
	switch {
	case f.query == "":
		return ""
	case f.total == 0:
		return "No match"
	case f.cur >= 0:
		return itoa(f.cur+1) + " of " + itoa(f.total)
	}
	return plural(f.total, "match", "matches")
}

func (a *App) pasteInto(c *ui.Context, p Pane) {
	txt := c.ReadClipboard()
	if txt == "" {
		a.Toast("The clipboard is empty.")
		return
	}
	pasteText(p, txt)
}

func pasteText(p Pane, txt string) {
	t := p.Term()
	t.ClearSelection()
	t.ScrollToBottom()
	p.Send(t.Paste(txt))
}

func (a *App) pasteHere(c *ui.Context, s *Style, box ui.Element, p Pane, ps *paneState) {
	at := ps.paste
	if at == nil {
		return
	}
	b := box.Bounds()
	const w = 96
	y := at.Y - 72
	if y < 4 {
		y = min(at.Y+24, b.H-52)
	}
	bubble := ui.ButtonBase(c.Key("paste-here")).Absolute().Left(min(max(at.X-w/2, 4), b.W-w-4)).Top(max(y, 4)).Width(w).Height(48).Radius(24).
		Center().Background(s.Raised).Border(1, s.Line2).Label("Paste").KeepFocus().Children(func() {
		s.Txt(c, "Paste", s.Type.Button, s.Text)
	})
	if bubble.Clicked() {
		ps.paste = nil
		a.pasteInto(c, p)
	}
}

func (a *App) selectionTools(c *ui.Context, s *Style, box ui.Element, p Pane, ps *paneState, frame termview.Frame) {
	t := p.Term()
	first, last := -1, -1
	for i, line := range frame.Lines {
		if line.SelFrom < line.SelTo {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 || ps.cellW <= 0 || ps.cellH <= 0 || ps.pressOnly {
		return
	}
	b := box.Bounds()
	if b.W < 44 || b.H < 44 {
		return
	}
	a.onBack("selection", t.ClearSelection)
	left, right := frame.Lines[first].SelFrom, frame.Lines[last].SelTo
	x1, x2 := ps.offX+float32(left)*ps.cellW, ps.offX+float32(right)*ps.cellW
	y1, y2 := ps.offY+float32(first)*ps.cellH, ps.offY+float32(last+1)*ps.cellH

	handle := func(id string, x, y float32, col, row, otherCol, otherRow int, start bool) {
		d := float32(10)
		if start {
			d = -d
		}
		cx := min(max(x+d, 10), b.W-10)
		cy := min(max(y+d, 10), b.H-10)
		h := ui.Box(c.Key(id)).Absolute().Left(cx-22).Top(cy-22).Size(44, 44).Label(id)
		h.Children(func() {
			ui.Box(c).Absolute().Left(13).Top(13).Size(18, 18).Radius(9).Background(s.Accent).Border(2, s.Pane)
		})
		type drag struct {
			x, y   float32
			anchor termview.Point
			active bool
		}
		state := ui.Local(h, "drag", func() drag { return drag{} })
		if dx, dy, ok := h.Dragged(); ok && (dx != 0 || dy != 0) {
			if !state.active {
				state.x, state.y = ps.offX+(float32(col)+0.5)*ps.cellW, ps.offY+(float32(row)+0.5)*ps.cellH
				state.anchor = t.PointAt(otherCol, otherRow)
				state.active = true
			}
			state.x += dx
			state.y += dy
			at := t.PointAt(ps.cellAt(state.x, state.y))
			before := at.Row < state.anchor.Row || at.Row == state.anchor.Row && at.Col < state.anchor.Col
			t.Select(state.anchor)
			if start == before {
				t.Extend(at)
			}
			c.Invalidate()
		}
		if _, _, end := h.DragEnded(); end || h.PressCanceled() {
			state.active = false
		}
	}
	handle("Selection start", x1, y1, left, first, right-1, last, true)
	handle("Selection end", x2, y2, right-1, last, left, first, false)
	wide := float32(168)
	if ps.look {
		wide = 84
	}
	w := min(wide, b.W-8)
	x := min(max((x1+x2-w)/2, 4), b.W-w-4)
	y := y1 - 84
	if y < 4 {
		y = y2 + 36
		if y+52 > b.H {
			y = max(4, (b.H-48)/2)
		}
	}
	ui.Row(c.Key("selection-actions")).Absolute().Left(x).Top(y).Width(w).Height(48).Radius(24).Background(s.Raised).Border(1, s.Line2).AlignItems(ui.Center).Children(func() {
		button := func(label string) bool {
			return ui.ButtonBase(c.Key(label)).Grow(1).Basis(0).Height(48).Radius(24).Center().Label(label).KeepFocus().Children(func() {
				s.Txt(c, label, s.Type.Button, s.Text)
			}).Clicked()
		}
		if button("Copy") {
			a.copySelection(p)
		}
		if ps.look {
			return
		}
		ui.Box(c).Size(1, 20).Background(s.Line2)
		if button("Paste") {
			a.pasteInto(c, p)
		}
	})
}
