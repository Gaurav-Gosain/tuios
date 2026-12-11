package term

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/copymode"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/internal/config"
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
	// Notify shows a short message.
	Notify func(text string)
	// Buffer keeps text copied in a pane as the newest paste buffer.
	Buffer func(pane, text string)
	// Translate maps a key typed in copy mode to the copy mode key of the
	// action the user bound it to.
	Translate func(k string) (string, bool)
}

var copyNative = map[string]string{
	config.ActionCopyModeExit:         "q",
	config.ActionCopyModeWordForward:  "w",
	config.ActionCopyModeWordBackward: "b",
}

// CopyActions has r start copy mode (the leader and [), hints and the
// copy mode search on
// the pane the action names, or on focused() when it names none. It also
// maps copy mode keys through r.
func (ps *Panes) CopyActions(r *keys.Router, focused func() string) {
	ps.Hooks.Translate = func(k string) (string, bool) { return r.ViewKey(config.TableCopyMode, k, copyNative) }
	start := func(kind string) func(keys.Action) {
		return func(a keys.Action) {
			id := a.Pane
			if id == "" {
				id = focused()
			}
			if p := ps.m[id]; p != nil {
				p.Copy(kind)
			}
		}
	}
	r.Handle(start(CopyMode), "prefix_selection")
	r.Handle(start(CopyHints), config.ActionHints)
	r.Handle(start(CopySearch), config.ActionCopyModeSearchForward)
	r.Handle(start(CopySearchBack), config.ActionCopyModeSearchBackward)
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
		switch {
		case !p.set.HintsOpen:
			p.notify(locales.HintOpenOff())
		case strings.Contains(e.Hint, "://"):
			c.OpenURL(e.Hint)
		case strings.Contains(e.Hint, "/"):
			p.notify(locales.HintNoFile(e.Hint))
		default:
			p.notify(locales.HintNotOpenable())
		}
	}
}
