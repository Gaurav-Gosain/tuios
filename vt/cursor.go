package vt

import (
	"image/color"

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

	fgIndex, ulIndex uint8
}

func (c *Cursor) snapshotPen() uv.Style {
	pen := c.Pen
	c.placeholderColors(&pen)
	return pen
}

const basicPenFlag = 1 << 7

func penIndexColor(index uint8) color.Color {
	if index&basicPenFlag != 0 {
		return ansi.BasicColor(index &^ basicPenFlag)
	}
	return ansi.IndexedColor(index - 1)
}

//go:noinline
func (c *Cursor) placeholderColors(style *uv.Style) {
	if c.fgIndex != 0 {
		style.Fg = penIndexColor(c.fgIndex)
	}
	if c.ulIndex != 0 {
		style.UnderlineColor = penIndexColor(c.ulIndex)
	}
}
