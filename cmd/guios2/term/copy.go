package term

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/copymode"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/inbox"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	"github.com/Gaurav-Gosain/tuios/internal/timemarks"
)

// Ways to start copy mode (Pane.Copy).
const (
	CopyMode       = "copy"
	CopyHints      = "hints"
	CopyHintsAll   = "hints_all"
	CopyPaths      = "paths"
	CopySearch     = "search"
	CopySearchBack = "search_back"
)

// Hooks are what panes ask of the app. Each may be nil.
type Hooks struct {
	// Hints reads the current label and opening preferences.
	Hints func() config.HintsConfig
	// Notify shows a short message.
	Notify func(text string)
	// Buffer keeps text copied in a pane as the newest paste buffer.
	Buffer func(pane, text string)
	// Translate maps a key typed in copy mode to the copy mode key of the
	// action the user bound it to.
	Translate func(k string) (string, bool)
	// Dialect is how to quote a path that is pasted in the pane id.
	Dialect func(id string) pastequote.Dialect
	// Open opens a link or a path printed in the pane id, a click with
	// Ctrl or Cmd, and reports whether it did. A URL it leaves opens in
	// the browser.
	Open func(id, link string) bool
	// OpenHere opens a path or a file link printed in the pane id with an app
	// of this machine.
	OpenHere func(id, link string)
	// Shown returns the panes that take labels: the focused one, and with all
	// also the others that show, nearest first.
	Shown func(id string, all bool) []Shown
	// PasteBuffer pastes the newest paste buffer into the pane id.
	PasteBuffer func(id string)
	// Capture reads the text of the pane id with its commands, as the
	// daemon's capture-pane gives it, and calls done on the UI goroutine.
	Capture func(id string, done func(raw []byte, err error))
	// Times reads when the commands and agent turns of the pane id ran, and
	// calls done on the UI goroutine with the daemon's rows and how many rows
	// of scrollback it holds.
	Times func(id string, done func(marks []timemarks.Mark, scrollback int))
	// Inbox is the daemon's Inbox. A pane whose agent waits on an
	// approval shows a decision bar from it. Nil shows none.
	Inbox *inbox.Inbox
	// Wake ends the screensaver when it shows, and reports whether it
	// did. A key, text or paste that ends it does not reach the pane.
	Wake func() bool
}

// Shown is a pane that shows.
type Shown struct {
	ID string
	// Covered reports whether something covers a point of the window over the
	// pane.
	Covered func(at ui.Point) bool
}

func (p *Pane) notify(text string) {
	if p.hooks != nil && p.hooks.Notify != nil {
		p.hooks.Notify(text)
	}
}

// Copy starts copy mode on the pane in the way kind names, and reports
// whether it started. Hints do not start on a pane with nothing to label.
func (p *Pane) Copy(kind string) bool {
	switch kind {
	case CopyHints:
		all := p.hooks != nil && p.hooks.Hints != nil && p.hooks.Hints().AllPanes
		return p.label(all, false)
	case CopyHintsAll:
		return p.label(true, false)
	case CopyPaths:
		return p.label(false, true)
	}
	t := p.term.Peek()
	if t == nil {
		return false
	}
	m := p.mode(t)
	m.SetShown(p.copyRows(t))
	switch kind {
	case CopySearch, CopySearchBack:
		m.Search(kind == CopySearchBack)
	}
	p.copy.Set(m)
	return true
}

func (p *Pane) mode(t *terminal.Terminal) *copymode.Mode {
	cols, _ := t.Size()
	m := copymode.New(t.History(), t.Text(), cols)
	if p.hooks != nil {
		m.Translate = p.hooks.Translate
		if p.hooks.Hints != nil {
			m.HintConfig = p.hooks.Hints()
		}
	}
	return m
}

func (p *Pane) label(all, paths bool) bool {
	shown := []Shown{{ID: p.ID}}
	if p.group != nil && p.hooks != nil && p.hooks.Shown != nil {
		if got := p.hooks.Shown(p.ID, all); len(got) > 0 {
			shown = got
		}
	}
	p.group.endHints()
	var panes []copymode.HintPane
	var on []*Pane
	for _, sh := range shown {
		q := p
		if sh.ID != p.ID {
			q = p.group.m[sh.ID]
		}
		if q == nil || q.term.Peek() == nil {
			if sh.ID == p.ID {
				return false
			}
			continue
		}
		t := q.term.Peek()
		m, view := q.mode(t), t.Viewport()
		m.SetShown(max(view.Rows, 1))
		it := copymode.HintPane{ID: q.ID, Mode: m, Top: view.Top}
		it.Row, _ = t.CursorRow()
		it.Col = ansi.StringWidth(strings.TrimRight(t.RowText(it.Row-view.Top), " "))
		if sh.Covered != nil {
			look := q.look(t)
			it.Hidden = func(row, col int) bool {
				x, y := q.view.LocalToWindow(look.PadX+(float32(col)+0.5)*look.CellWidth(), look.PadY+(float32(row)+0.5)*look.RowHeight)
				return sh.Covered(ui.Point{X: x, Y: y})
			}
		}
		panes, on = append(panes, it), append(on, q)
	}
	if !copymode.Label(panes, paths) {
		switch {
		case paths:
			p.notify("No path to label in this pane.")
		case all:
			p.notify("Nothing to label in the panes on this workspace.")
		default:
			p.notify("Nothing to label in this pane.")
		}
		return false
	}
	for i, q := range on {
		q.copy.Set(panes[i].Mode)
	}
	return true
}

// HintLabels returns the labels that show, by the text each is on.
func (ps *Panes) HintLabels() map[string]string {
	out := map[string]string{}
	for _, p := range ps.m {
		if m := p.copy.Peek(); m != nil {
			m.Labels(out)
		}
	}
	return out
}

// EndHints takes the labels off every pane.
func (ps *Panes) EndHints() { ps.endHints() }

func (ps *Panes) endHints() {
	if ps == nil {
		return
	}
	for _, p := range ps.m {
		if m := p.copy.Peek(); m != nil && m.Hinting() {
			p.copy.Set(nil)
		}
	}
}

// Copying tells whether the pane is in copy mode. It tracks.
func (p *Pane) Copying() bool { return p.copy.Get() != nil }

func (p *Pane) copyRows(t *terminal.Terminal) int {
	return max(t.Viewport().Rows-2, 1)
}

func (p *Pane) look(t *terminal.Terminal) copymode.Look {
	f := Font(p.set)
	rowH, top, ok := t.RowMetrics()
	if !ok {
		size, lh := f.Size, f.LineHeight
		if size == 0 {
			size = 13
		}
		if lh == 0 {
			lh = 1
		}
		rowH, top = float32(math.Ceil(float64(size*lh*1.32))), padY
	}
	size := f.Size
	if size == 0 {
		size = 13
	}
	cell := func() float32 {
		scale := max(p.ctx.Scale().Get()*p.ctx.Zoom(), 1)
		return float32(math.Ceil(float64(size*0.6*scale-0.05))) / scale
	}
	return copymode.Look{Font: f, RowHeight: rowH, Cell: cell, PadX: padX, PadY: top}
}

func (p *Pane) copyView(c *ui.Context, t *terminal.Terminal, m *copymode.Mode) ui.Element {
	rows := func() int { return p.copyRows(t) }
	if m.Hinting() {
		rows = func() int { return max(t.Viewport().Rows, 1) }
	}
	return copymode.View(m, p.look(t), rows, func(e copymode.Effect) {
		p.copyEffect(c, t, e)
	})
}

func (p *Pane) copyEffect(c *ui.Context, t *terminal.Terminal, e copymode.Effect) {
	keep := func(text string) {
		c.Clipboard().SetText(text)
		if p.hooks != nil && p.hooks.Buffer != nil {
			p.hooks.Buffer(p.ID, text)
		}
	}
	if e.Copy != "" {
		keep(e.Copy)
	}
	if e.Close {
		p.copy.Set(nil)
	}
	if e.Ends {
		p.group.endHints()
	}
	if e.Hint == "" {
		return
	}
	from := p
	if p.group != nil && p.group.m[e.From] != nil {
		from = p.group.m[e.From]
	}
	if e.Here {
		if p.hooks != nil && p.hooks.OpenHere != nil {
			p.hooks.OpenHere(from.ID, e.Hint)
		}
		return
	}
	keep(e.Hint)
	switch e.HintAction {
	case copymode.HintType:
		t.Paste(e.Hint)
		p.notify(locales.HintTyped(utf8.RuneCountInString(e.Hint)))
	case copymode.HintOpen:
		enabled := p.set.HintsOpen
		if p.hooks != nil && p.hooks.Hints != nil {
			enabled = p.hooks.Hints().OpenEnabled()
		}
		if !enabled {
			p.notify(locales.HintOpenOff())
			return
		}
		if !from.openLink(e.Hint) {
			c.OpenURL(e.Hint)
		}
	}
}
