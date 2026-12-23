package vt

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// CursorStyle represents a cursor style.
type CursorStyle int

// Cursor styles.
const (
	CursorBlock CursorStyle = iota
	CursorUnderline
	CursorBar
)

const (
	defaultCursorStyle  = CursorBlock
	defaultCursorSteady = true
)

// Cursor represents a cursor in a terminal.
type Cursor struct {
	Pen  uv.Style // style of the next printed character
	Link uv.Link  // hyperlink of the next printed character

	uv.Position

	Hidden bool // whether the guest hid the cursor (DECTCEM)
	// Protected says DECSCA protects what is printed next from a selective
	// erase. DECSC saves it with the rest of the cursor.
	Protected bool

	// A placeholder uses palette indices as IDs. Store index + 1 so zero
	// means the pen colour already has the value the guest wrote.
	fgIndex, ulIndex uint8
}

func (c *Cursor) snapshotPen() uv.Style {
	pen := c.Pen
	c.placeholderColors(&pen)
	return pen
}

func (c *Cursor) placeholderColors(style *uv.Style) {
	if c.fgIndex != 0 {
		style.Fg = ansi.IndexedColor(c.fgIndex - 1)
	}
	if c.ulIndex != 0 {
		style.UnderlineColor = ansi.IndexedColor(c.ulIndex - 1)
	}
}
