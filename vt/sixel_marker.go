package vt

import (
	"bytes"
	"strings"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/charmbracelet/x/ansi/kitty"
)

const sixelMarkerRune = '\U0010EEED'

// SixelMarkerLead is the UTF-8 encoding of sixelMarkerRune, for a byte
// compare on the hot path.
const SixelMarkerLead = "\xf4\x8e\xbb\xad"

const sixelDigits = 297

// SixelMaxCells bounds an image's rows and columns: a marker states them in
// one mark each.
const SixelMaxCells = sixelDigits - 1

// SixelMaxID is the largest image id a marker can carry. Id 0 names no image:
// the cells are reserved and the compositor draws them blank.
const SixelMaxID = sixelDigits*sixelDigits - 1

// IsSixelMarker reports whether a cell's content is a sixel image cell. It is
// a byte compare, cheap enough for every cell of every frame.
func IsSixelMarker(content string) bool {
	return len(content) >= len(SixelMarkerLead) && content[:len(SixelMarkerLead)] == SixelMarkerLead
}

// SixelMarker is the cell content for row and column of image id. The sixel
// marker functions are the cell format of a sixel image, for a host that
// draws the cells.
func SixelMarker(id uint32, row, col int) string {
	var b strings.Builder
	b.Grow(4 + 4*3)
	b.WriteRune(sixelMarkerRune)
	b.WriteRune(kitty.Diacritic(max(0, min(row, SixelMaxCells))))
	b.WriteRune(kitty.Diacritic(max(0, min(col, SixelMaxCells))))
	id = min(id, SixelMaxID)
	b.WriteRune(kitty.Diacritic(int(id / sixelDigits)))
	b.WriteRune(kitty.Diacritic(int(id % sixelDigits)))
	return b.String()
}

// ParseSixelMarker reads a marker cell back. It reports false for content
// that is not a complete marker, which the compositor then draws blank.
func ParseSixelMarker(content string) (id uint32, row, col int, ok bool) {
	if !IsSixelMarker(content) {
		return 0, 0, 0, false
	}
	var digits [4]int
	n := 0
	for _, r := range content[len(SixelMarkerLead):] {
		if n == len(digits) {
			return 0, 0, 0, false
		}
		d, found := diacriticIndex()[r]
		if !found {
			return 0, 0, 0, false
		}
		digits[n] = d
		n++
	}
	if n != len(digits) {
		return 0, 0, 0, false
	}
	return uint32(digits[2]*sixelDigits + digits[3]), digits[0], digits[1], true
}

// SixelCells returns the rows and columns an image covers at the given cell
// size, bounded so a marker can state every one of them.
func SixelCells(cmd *SixelCommand, cellW, cellH int) (rows, cols int) {
	return min(cmd.RowsForHeight(cellH), SixelMaxCells), min(cmd.ColsForWidth(cellW), SixelMaxCells)
}

// StripSixelMarkers replaces every sixel marker in s with a space, for text
// that leaves the grid as text: a copy, a search, a capture.
func StripSixelMarkers(s string) string {
	if !strings.Contains(s, SixelMarkerLead) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		j := strings.Index(s[i:], SixelMarkerLead)
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+j])
		b.WriteByte(' ')
		i += j + len(SixelMarkerLead)
		for i < len(s) {
			r, size := utf8.DecodeRuneInString(s[i:])
			if _, mark := diacriticIndex()[r]; !mark {
				break
			}
			i += size
		}
	}
	return b.String()
}

// SixelPassthroughFunc receives a guest's sixel image and the cursor it was
// drawn at, and returns the id to mark the image's cells with, or 0 when the
// image will not be shown.
type SixelPassthroughFunc func(cmd *SixelCommand, cursorX, cursorY int) uint32

// CellText is a cell's content as text: a space for a sixel image cell, the
// content otherwise. Text that leaves the grid (a capture, a copy, a search,
// a saved history) reads cells through it, so no marker escapes as text.
func CellText(content string) string {
	if IsSixelMarker(content) {
		return " "
	}
	return content
}

// BlankSixelCell turns an image cell into a blank that keeps its background.
// It reports whether the cell was one. It is for a host that keeps or copies
// cells without the image, such as a saved history.
func BlankSixelCell(c *uv.Cell) bool {
	if c == nil || !IsSixelMarker(c.Content) {
		return false
	}
	bg := c.Style.Bg
	*c = uv.Cell{Content: " ", Width: 1}
	c.Style.Bg = bg
	return true
}

// NoteImageIDs adds to ids the id of every sixel image that has a cell on the
// screen, and on the main screen too while the alternate one is up. It decodes
// only the marker cells.
func (e *Emulator) NoteImageIDs(ids map[uint32]bool) {
	e.scr.buf.noteImageIDs(ids)
	if e.IsAltScreen() {
		e.scrs[0].buf.noteImageIDs(ids)
	}
}

func (g *grid) noteImageIDs(ids map[uint32]bool) {
	g.readMu.Lock()
	defer g.readMu.Unlock()
	for y := range g.rows {
		if !g.rows[y].live {
			continue
		}
		cells := g.rows[y].cells
		for _, c := range cells[:min(len(cells), g.width)] {
			if c.flags&cellGrapheme == 0 {
				continue
			}
			if id, _, _, ok := ParseSixelMarker(g.tab.clusters[c.r]); ok {
				ids[id] = true
			}
		}
	}
}

// NoteScrollbackImageIDs adds to ids the id of every sixel image that has a
// cell in the main screen's history. It looks for the marker bytes in the
// packed rows and decodes no line.
func (e *Emulator) NoteScrollbackImageIDs(ids map[uint32]bool) {
	if sb := e.scrs[0].scrollback; sb != nil {
		sb.noteImageIDs(ids)
	}
}

func (sb *Scrollback) noteImageIDs(ids map[uint32]bool) {
	lead := []byte(SixelMarkerLead)
	var decBuf []byte
	var endsBuf [sbChunkLines]uint32
	decChunk := -1
	last := ""
	for i := 0; i < sb.length; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		limit := min(c.lineCount(), li+sb.length-i)
		raw = raw[start:ends[limit-1]]
		i += limit - li
		for at := bytes.Index(raw, lead); at >= 0; at = bytes.Index(raw, lead) {
			if at >= 2 && raw[at-2] == sbGrapheme && int(raw[at-1]) <= len(raw)-at {
				if marker := raw[at : at+int(raw[at-1])]; string(marker) != last {
					last = string(marker)
					if id, _, _, ok := ParseSixelMarker(last); ok {
						ids[id] = true
					}
				}
			}
			raw = raw[at+len(lead):]
		}
	}
}
