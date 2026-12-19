package ui

// CursorMode says how a text field shows its caret.
type CursorMode uint8

const (
	// CursorAuto uses the terminal's own cursor when the host shows one
	// (Frame.HostCursor), and a drawn caret when it does not.
	CursorAuto CursorMode = iota
	// CursorTerminal always asks for the terminal's own cursor. The
	// terminal gives it its blink, its shape and the place for an input
	// method.
	CursorTerminal
	// CursorDrawn always draws the caret into the cells.
	CursorDrawn
)

// CursorShape is the shape of a caret.
type CursorShape uint8

const (
	// ShapeDefault is the terminal's own shape for the terminal cursor. A
	// drawn caret is a block on a character and a bar after the text.
	ShapeDefault CursorShape = iota
	ShapeBlock
	// ShapeBar is a thin bar. A drawn bar can not sit between two cells, so
	// on a character it draws as an underline.
	ShapeBar
	ShapeUnderline
)

// Blink says whether a caret blinks.
type Blink uint8

const (
	// BlinkDefault leaves the terminal cursor's blink to the terminal and
	// keeps a drawn caret steady, so an idle field wakes nothing.
	BlinkDefault Blink = iota
	BlinkOn
	BlinkOff
)

// CursorStyle is the look of a caret: its shape and its blink.
type CursorStyle struct {
	Shape CursorShape
	Blink Blink
}
