// Package state keeps the screen of a pane as TRP screen state, and turns
// two screens into the PaneState diff between them, a PaneState back into a
// screen, and a screen change into the VT bytes that draw it.
//
// The server of a pane that falls behind sends screens instead of every
// byte of output, so a slow or lossy link shows the newest screen. Section
// 7.3 of docs/protocol/TRP.md describes the messages.
package state

import (
	"errors"
	"slices"
	"strconv"
	"unicode/utf8"

	"tuios.dev/trp/msg"
)

// Limits a receiver holds a PaneState to.
const (
	// MaxCols and MaxRows bound the size of a screen.
	MaxCols = 4096
	MaxRows = 4096
	// MaxStyles bounds the style table of one PaneState.
	MaxStyles    = 1 << 16
	maxCellBytes = 32
)

// Run is text in one style, from column Col. A run holds whole cells: a
// wide character takes two columns.
type Run struct {
	Col   int
	Style msg.Style
	Text  string
}

// Line is the runs of one row, in rising column order. A cell no run covers
// is a blank in the default style.
type Line []Run

// Cursor is the cursor of a screen.
type Cursor struct {
	X, Y   int
	Hidden bool
	// Shape is 0 default, 1 block, 2 underline, 3 bar.
	Shape int
	Blink bool
}

// Screen is the visible screen of a pane.
type Screen struct {
	Cols, Rows int
	// Lines has Rows entries.
	Lines  []Line
	Cursor Cursor
	Title  string
}

// NewScreen returns a blank screen.
func NewScreen(cols, rows int) *Screen {
	return &Screen{Cols: cols, Rows: rows, Lines: make([]Line, rows)}
}

// Clone returns a copy of s that shares no lines with it.
func (s *Screen) Clone() *Screen {
	c := *s
	c.Lines = make([]Line, len(s.Lines))
	for i, l := range s.Lines {
		c.Lines[i] = slices.Clone(l)
	}
	return &c
}

// Equal reports whether s and o show the same screen.
func (s *Screen) Equal(o *Screen) bool {
	if s.Cols != o.Cols || s.Rows != o.Rows || s.Cursor != o.Cursor || s.Title != o.Title {
		return false
	}
	return slices.EqualFunc(s.Lines, o.Lines, func(a, b Line) bool { return slices.Equal(a, b) })
}

// Scroll returns how many rows cur looks scrolled up from base: the shift
// that makes the most rows of cur equal to rows of base, when it beats no
// shift by at least two rows. It returns 0 when the sizes differ.
func Scroll(base, cur *Screen) int {
	if base == nil || base.Cols != cur.Cols || base.Rows != cur.Rows || cur.Rows < 3 {
		return 0
	}
	n := cur.Rows
	hb := make([]uint64, n)
	hc := make([]uint64, n)
	for y := range n {
		hb[y], hc[y] = hashLine(base.Lines[y]), hashLine(cur.Lines[y])
	}
	same := func(s int) int {
		m := 0
		for y := 0; y+s < n; y++ {
			if hc[y] == hb[y+s] && len(cur.Lines[y]) > 0 && slices.Equal(cur.Lines[y], base.Lines[y+s]) {
				m++
			}
		}
		return m
	}
	best, bestSame := 0, same(0)+1
	for s := 1; s < n; s++ {
		if n-s <= bestSame {
			break
		}
		if m := same(s); m > bestSame {
			best, bestSame = s, m
		}
	}
	return best
}

func hashLine(l Line) uint64 {
	h := uint64(14695981039346656037)
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	for _, r := range l {
		mix(uint64(r.Col))
		mix(uint64(r.Style.Fg)<<32 | uint64(r.Style.Bg))
		mix(uint64(r.Style.Attrs)<<32 | uint64(r.Style.UnderlineColor))
		for i := 0; i < len(r.Style.Link); i++ {
			mix(uint64(r.Style.Link[i]))
		}
		for i := 0; i < len(r.Text); i++ {
			mix(uint64(r.Text[i]))
		}
	}
	return h
}

func shifted(s *Screen, n int) []Line {
	out := make([]Line, s.Rows)
	copy(out, s.Lines[min(n, s.Rows):])
	return out
}

// Diff returns the PaneState that turns base, the state at baseSeq, into
// cur, the state at newSeq. A nil base, or one of another size, gives a whole
// screen with base_seq 0.
func Diff(pane string, base *Screen, baseSeq uint64, cur *Screen, newSeq uint64) *msg.PaneState {
	ps := &msg.PaneState{Pane: pane, NewSeq: newSeq, Cols: uint32(cur.Cols), RowsTotal: uint32(cur.Rows), Title: cur.Title}
	c := cur.Cursor
	ps.Cursor = &msg.Cursor{X: uint32(c.X), Y: uint32(c.Y), Hidden: c.Hidden, Shape: uint32(c.Shape), Blink: c.Blink}
	var from []Line
	if base != nil && base.Cols == cur.Cols && base.Rows == cur.Rows {
		ps.BaseSeq = baseSeq
		s := Scroll(base, cur)
		ps.Scrolled = uint32(s)
		from = shifted(base, s)
	} else {
		from = make([]Line, cur.Rows)
	}
	styles := map[msg.Style]uint32{}
	for y, l := range cur.Lines {
		if slices.Equal(l, from[y]) {
			continue
		}
		row := msg.Row{Y: uint32(y), Runs: make([]msg.Run, 0, len(l))}
		for _, r := range l {
			i, ok := styles[r.Style]
			if !ok {
				i = uint32(len(ps.Styles))
				styles[r.Style] = i
				ps.Styles = append(ps.Styles, r.Style)
			}
			row.Runs = append(row.Runs, msg.Run{Col: uint32(r.Col), Style: i, Text: r.Text})
		}
		ps.Rows = append(ps.Rows, row)
	}
	return ps
}

// ErrBase reports a PaneState whose base is not the screen it was applied
// to.
var ErrBase = errors.New("trp/state: the state does not apply to this base")

// ErrMalformed reports a PaneState that breaks the limits of section 7.3.
var ErrMalformed = errors.New("trp/state: malformed screen state")

// Apply returns the screen that ps makes of base. base must be the state at
// ps.BaseSeq, or nil when ps.BaseSeq is 0. Apply does not change base.
func Apply(base *Screen, ps *msg.PaneState) (*Screen, error) {
	cols, rows := int(ps.Cols), int(ps.RowsTotal)
	if cols < 1 || rows < 1 || cols > MaxCols || rows > MaxRows || len(ps.Styles) > MaxStyles {
		return nil, ErrMalformed
	}
	var out *Screen
	switch {
	case ps.BaseSeq == 0:
		out = NewScreen(cols, rows)
	case base == nil || base.Cols != cols || base.Rows != rows || int(ps.Scrolled) >= rows:
		return nil, ErrBase
	default:
		out = &Screen{Cols: cols, Rows: rows, Lines: shifted(base, int(ps.Scrolled))}
	}
	for _, row := range ps.Rows {
		if int(row.Y) >= rows {
			return nil, ErrMalformed
		}
		l := make(Line, 0, len(row.Runs))
		next := 0
		for _, r := range row.Runs {
			if int(r.Col) < next || int(r.Col) >= cols || int(r.Style) >= len(ps.Styles) || r.Text == "" {
				return nil, ErrMalformed
			}
			if len(r.Text) > cols*maxCellBytes {
				return nil, ErrMalformed
			}
			l = append(l, Run{Col: int(r.Col), Style: ps.Styles[r.Style], Text: r.Text})
			next = int(r.Col) + 1
		}
		out.Lines[row.Y] = l
	}
	if c := ps.Cursor; c != nil {
		out.Cursor = Cursor{X: min(int(c.X), cols-1), Y: min(int(c.Y), rows-1), Hidden: c.Hidden, Shape: int(min(c.Shape, 3)), Blink: c.Blink}
	}
	out.Title = ps.Title
	return out, nil
}

// Repaint returns the VT bytes that turn a terminal that shows from into one
// that shows to. A nil from, or one of another size, paints every row. It
// erases rows with EL, not the whole screen with ED 2, so a terminal that
// drops its kitty pictures on ED 2 keeps the pictures the rows hold.
// The bytes reset the pen, insert mode, origin mode, the scroll margins and
// the G0 character set first, so they draw the same on a terminal whose
// modes went stale.
func Repaint(from, to *Screen) []byte {
	b := make([]byte, 0, 256)
	b = append(b, "\x1b[0m\x1b(B\x1b[4l\x1b[?6l\x1b[r"...)
	var old []Line
	full := from == nil || from.Cols != to.Cols || from.Rows != to.Rows
	if full {
		old = make([]Line, to.Rows)
	} else {
		s := Scroll(from, to)
		if s > 0 {
			b = cup(b, 0, to.Rows-1)
			for range s {
				b = append(b, '\n')
			}
		}
		old = shifted(from, s)
	}
	for y, l := range to.Lines {
		if !full && slices.Equal(l, old[y]) {
			continue
		}
		b = cup(b, 0, y)
		b = append(b, "\x1b[0m\x1b[2K"...)
		for _, r := range l {
			b = cup(b, r.Col, y)
			b = sgr(b, r.Style)
			if r.Style.Link != "" {
				b = append(b, "\x1b]8;;"...)
				b = appendClean(b, r.Style.Link)
				b = append(b, "\x1b\\"...)
			}
			b = appendClean(b, r.Text)
			if r.Style.Link != "" {
				b = append(b, "\x1b]8;;\x1b\\"...)
			}
		}
	}
	b = append(b, "\x1b[0m"...)
	if from == nil || from.Title != to.Title {
		b = append(b, "\x1b]2;"...)
		b = appendClean(b, to.Title)
		b = append(b, '\a')
	}
	c := to.Cursor
	if from == nil || from.Cursor.Shape != c.Shape || from.Cursor.Blink != c.Blink {
		b = append(b, "\x1b["...)
		b = strconv.AppendInt(b, int64(cursorStyle(c)), 10)
		b = append(b, " q"...)
	}
	b = cup(b, c.X, c.Y)
	if c.Hidden {
		b = append(b, "\x1b[?25l"...)
	} else {
		b = append(b, "\x1b[?25h"...)
	}
	return b
}

func cursorStyle(c Cursor) int {
	if c.Shape == 0 {
		return 0
	}
	n := c.Shape * 2
	if c.Blink {
		n--
	}
	return n
}

func cup(b []byte, x, y int) []byte {
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(y+1), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(x+1), 10)
	return append(b, 'H')
}

func appendClean(b []byte, s string) []byte {
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			r = utf8.RuneError
		}
		b = utf8.AppendRune(b, r)
	}
	return b
}

// Colour encodings of msg.Style.
const (
	// RGB marks a colour as 0xRRGGBB.
	RGB = 1 << 24
	// Indexed marks a colour as a palette index.
	Indexed = 1 << 25
)

// Attribute bits of msg.Style.Attrs.
const (
	Bold = 1 << iota
	Faint
	Italic
	Underline
	Blink
	Reverse
	Hidden
	Strike
)

func sgr(b []byte, s msg.Style) []byte {
	b = append(b, "\x1b[0"...)
	for i, code := range [...]string{"1", "2", "3", "4", "5", "7", "8", "9"} {
		if s.Attrs&(1<<i) != 0 {
			b = append(b, ';')
			b = append(b, code...)
		}
	}
	b = colour(b, s.Fg, 30, 90, "38")
	b = colour(b, s.Bg, 40, 100, "48")
	b = colour(b, s.UnderlineColor, -1, -1, "58")
	return append(b, 'm')
}

func colour(b []byte, c uint32, base, bright int, ext string) []byte {
	switch {
	case c&RGB != 0:
		b = append(b, ';')
		b = append(b, ext...)
		b = append(b, ";2;"...)
		b = strconv.AppendUint(b, uint64(c>>16&0xff), 10)
		b = append(b, ';')
		b = strconv.AppendUint(b, uint64(c>>8&0xff), 10)
		b = append(b, ';')
		b = strconv.AppendUint(b, uint64(c&0xff), 10)
	case c&Indexed != 0:
		i := int(c & 0xff)
		b = append(b, ';')
		switch {
		case base >= 0 && i < 8:
			b = strconv.AppendInt(b, int64(base+i), 10)
		case base >= 0 && i < 16:
			b = strconv.AppendInt(b, int64(bright+i-8), 10)
		default:
			b = append(b, ext...)
			b = append(b, ";5;"...)
			b = strconv.AppendInt(b, int64(i), 10)
		}
	}
	return b
}
