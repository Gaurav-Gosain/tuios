// Package slot is the seam between the shell, which places panes on the
// stage, and what a pane shows. The shell owns the slot: its box, its place
// and its size. A slot function owns what is inside it.
//
// The shell makes a pane's slot once, when the pane comes to the stage, and
// keeps it while the pane stays in the session: a resize, a new split, a
// zoom or a ratio drag moves and sizes the slot and never runs the slot
// function again. A session switch makes the slots of the new session.
package slot

import (
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Pane is what a slot function gets.
type Pane struct {
	// Pane is the pane's record, Session its session's.
	*store.Pane
	Session *store.Session
	Store   *store.Store
	// Focused tells whether the pane has its session's focus.
	Focused ui.Reader[bool]
	// Rect is the slot's box on the stage, in DIPs. It changes with the
	// layout and the window size. The slot fills it: read it only for
	// what depends on the size, such as the terminal grid.
	Rect ui.Reader[layout.Rect]
	// Scroll takes the wheel and the touchpad before the slot does, and
	// tells whether it did: a sideways scroll of the scrolling layout.
	// DragTitle takes the presses and drags of the header, which move the pane.
	// Click hears a click in the pane that dragged nothing. Each may be nil.
	Scroll    func(ui.ScrollEvent) bool
	DragTitle func(ui.PointerEvent)
	Click     func()
	// Multifocus tells whether the pane is in the multifocus set, the
	// panes that take what is typed in the focused one. Nil means never.
	Multifocus func() bool
	// Floating tells whether the pane floats over a tiled layout, which its
	// header shows with a sign. Nil means never.
	Floating func() bool
	// Menu builds the menu of a right-click on the header. Nil shows none.
	Menu func(m *ui.Menu)
	// ToggleMultifocus puts the pane in the multifocus set or takes it
	// out, on Ctrl+Shift+click (Cmd+Shift on macOS) on the header. Nil
	// leaves the click alone.
	ToggleMultifocus func()
}

// Func makes the content of a pane's slot in the current parent, which
// is the slot's box. It runs once per slot, as a component.
type Func func(p Pane)

// Kinds of pane, for Register.
const (
	Terminal = "terminal"
	Browser  = "browser"
	TML      = "tml"
)

var (
	mu    sync.Mutex
	funcs = map[string]Func{}
)

// Register has fn make the slots of the panes of kind. Register at init,
// or before the window opens. A kind with no function shows Placeholder.
func Register(kind string, fn Func) {
	mu.Lock()
	defer mu.Unlock()
	funcs[kind] = fn
}

// KindOf returns the kind of a pane.
func KindOf(p proto.Pane) string {
	switch {
	case p.Browser():
		return Browser
	case p.Surface != "":
		return TML
	}
	return Terminal
}

// FuncFor returns the function that makes the slot of a pane of kind.
func FuncFor(kind string) Func {
	mu.Lock()
	defer mu.Unlock()
	if fn := funcs[kind]; fn != nil {
		return fn
	}
	return Placeholder
}

var (
	body = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center))
	note = s.Of(s.FontSize(12))
)

// Placeholder shows the pane's header and an empty body. It stands in for
// the slots of kinds no stream has registered yet.
func Placeholder(p Pane) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		Header(p)
		ui.Column().Style(body).Children(func() {
			ui.Text(p.Process).Style(note, s.TextColor(theme.Text4))
		})
	})
}
