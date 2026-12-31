package term

import (
	"math"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/copymode"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/inbox"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

// Ways to start copy mode (Pane.Copy).
const (
	CopyMode       = "copy"
	CopyHints      = "hints"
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
	// PasteBuffer pastes the newest paste buffer into the pane id.
	PasteBuffer func(id string)
	// Capture reads the text of the pane id with its commands, as the
	// daemon's capture-pane gives it, and calls done on the UI goroutine.
	Capture func(id string, done func(raw []byte, err error))
	// Inbox is the daemon's Inbox. A pane whose agent waits on an
	// approval shows a decision bar from it. Nil shows none.
	Inbox *inbox.Inbox
	// Wake ends the screensaver when it shows, and reports whether it
	// did. A key, text or paste that ends it does not reach the pane.
	Wake func() bool
}

func (p *Pane) notify(text string) {
	if p.hooks != nil && p.hooks.Notify != nil {
		p.hooks.Notify(text)
	}
}

// Copy starts copy mode on the pane in the way kind names, and reports
// whether it started. Hints do not start on a pane with nothing to label.
func (p *Pane) Copy(kind string) bool {
	t := p.term.Peek()
	if t == nil {
		return false
	}
	cols, _ := t.Size()
	m := copymode.New(t.History(), t.Text(), cols)
	if p.hooks != nil {
		m.Translate = p.hooks.Translate
		if p.hooks.Hints != nil {
			m.HintConfig = p.hooks.Hints()
		}
	}
	m.SetShown(p.copyRows(t))
	switch kind {
	case CopyHints:
		if !m.Hints() {
			p.notify(locales.CopyModeNoHints())
			return false
		}
	case CopySearch, CopySearchBack:
		m.Search(kind == CopySearchBack)
	}
	p.copy.Set(m)
	return true
}

// Copying tells whether the pane is in copy mode. It tracks.
func (p *Pane) Copying() bool { return p.copy.Get() != nil }

func (p *Pane) copyRows(t *terminal.Terminal) int {
	return max(t.Viewport().Rows-2, 1)
}

func (p *Pane) copyView(c *ui.Context, t *terminal.Terminal, m *copymode.Mode) ui.Element {
	f := Font(p.set)
	rowH, _, ok := t.RowMetrics()
	if !ok {
		size, lh := f.Size, f.LineHeight
		if size == 0 {
			size = 13
		}
		if lh == 0 {
			lh = 1
		}
		rowH = float32(math.Ceil(float64(size * lh * 1.32)))
	}
	look := copymode.Look{Font: f, RowHeight: rowH, PadX: padX, PadY: padY}
	return copymode.View(m, look, func() int { return p.copyRows(t) }, func(e copymode.Effect) {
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
	if e.Hint == "" {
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
		if !p.openLink(e.Hint) {
			c.OpenURL(e.Hint)
		}
	}
}
