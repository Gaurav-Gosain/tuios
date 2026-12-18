package ui

import "strings"

// EventKind says which fields of an Event are set.
type EventKind uint8

const (
	// KeyEvent is a key press: Key names it, Text holds what it types.
	KeyEvent EventKind = iota + 1
	// MouseEvent is a pointer event: Mouse holds it.
	MouseEvent
	// PasteEvent is a bracketed paste: Text holds it.
	PasteEvent
	// FocusEvent is the terminal gaining focus.
	FocusEvent
	// BlurEvent is the terminal losing focus.
	BlurEvent
)

// Mod is a set of modifier keys.
type Mod uint8

const (
	Shift Mod = 1 << iota
	Alt
	Ctrl
	Meta
)

// MouseButton is the button of a mouse event.
type MouseButton uint8

const (
	NoButton MouseButton = iota
	Left
	Middle
	Right
	WheelUp
	WheelDown
	WheelLeft
	WheelRight
)

// MouseAction is what the pointer did.
type MouseAction uint8

const (
	Press MouseAction = iota + 1
	Release
	Motion
	Wheel
)

// Mouse is a pointer event in cells, from the top left of the frame.
type Mouse struct {
	X, Y   int
	Button MouseButton
	Action MouseAction
	// Count is 1 for a click, 2 for a double click and 3 for a triple click.
	// It is set on Press.
	Count int
	Mod   Mod
}

// Event is one input event. Kind says which fields are set. ui/tea turns
// Bubble Tea messages into events, so components never import Bubble Tea.
type Event struct {
	Kind EventKind
	// Key is the key name as Bubble Tea spells it: "enter", "ctrl+shift+left",
	// "a", "space".
	Key string
	// Text is the text a key types, or the pasted text.
	Text  string
	Mouse Mouse
	// Agent numbers an event an agent sent through ui/agent. It is 0 for
	// input from the person. An agent event with no Kind asks for a draw.
	Agent uint64
}

// Key is a key event for name. Tests and hosts use it.
func Key(name string) Event {
	ev := Event{Kind: KeyEvent, Key: name}
	if len([]rune(name)) == 1 {
		ev.Text = name
	} else if name == "space" {
		ev.Text = " "
	}
	return ev
}

// Click is a left button press at x, y.
func Click(x, y int) Event {
	return Event{Kind: MouseEvent, Mouse: Mouse{X: x, Y: y, Button: Left, Action: Press, Count: 1}}
}

// Is reports whether ev is a key event for one of names.
func (ev Event) Is(names ...string) bool {
	if ev.Kind != KeyEvent {
		return false
	}
	for _, n := range names {
		if ev.Key == n {
			return true
		}
	}
	return false
}

// Printable reports whether ev is a key that types text with no ctrl or alt.
func (ev Event) Printable() bool {
	return ev.Kind == KeyEvent && ev.Text != "" &&
		!strings.HasPrefix(ev.Key, "ctrl+") && !strings.HasPrefix(ev.Key, "alt+")
}

// ActionKind is the intent an Action carries.
type ActionKind uint8

const (
	// None means the component did not use the event. The host may pass it on.
	None ActionKind = iota
	// Handled means the component used the event and has no intent to report,
	// such as a cursor move.
	Handled
	// Activate runs the item at Index: enter, or a double click.
	Activate
	// Select moves the selection to Index.
	Select
	// Dismiss asks to close: esc, or a click outside.
	Dismiss
	// Change says the value changed.
	Change
	// Copy asks the host to copy Text.
	Copy
	// Cut asks the host to copy Text. The component removed it.
	Cut
	// Paste asks the host to read its clipboard and send the text back as a
	// PasteEvent, for ctrl+v. A terminal's own paste comes as a PasteEvent
	// with no Paste first.
	Paste
)

// String names the kind.
func (k ActionKind) String() string {
	return [...]string{"none", "handled", "activate", "select", "dismiss", "change", "copy", "cut", "paste"}[min(int(k), 8)]
}

// Action is the intent a component returns from Update. The model decides
// what it means. There are no callbacks into the model.
type Action struct {
	Kind  ActionKind
	Index int
	Text  string
}

// Used reports whether the component used the event.
func (a Action) Used() bool { return a.Kind != None }
