package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo/ui"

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
		if s.IconButton(c.Key("older"), "chevron-up", "Previous match", 40, false).Clicked() {
			a.findStep(p, true)
		}
		if s.IconButton(c.Key("newer"), "chevron-down", "Next match", 40, false).Clicked() {
			a.findStep(p, false)
		}
		if s.IconButton(c.Key("close"), "x", "Close the search", 40, false).Clicked() {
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
	t := p.Term()
	t.ScrollToBottom()
	p.Send(t.Paste(txt))
}
