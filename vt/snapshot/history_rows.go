package snapshot

import (
	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

// HistoryRows is a HistoryPage that stays packed and decodes one line at a
// time. It holds about the bytes of the page, where the decoded lines take
// about a hundred times as much. Readers may share it.
type HistoryRows struct {
	first       int64
	packed      string
	starts      []uint32
	styles      []wireStyle
	wraps, pads []bool
}

// RowBuffer holds the memory that HistoryRows.Read decodes into.
type RowBuffer struct {
	cells []packedCell
	line  uv.Line
}

// Rows prepares p to decode its lines one at a time. Colours resolve against
// t's palette now, as Lines resolves them. A damaged page keeps the lines
// before the damage, and the error says what is wrong with it.
func (p *HistoryPage) Rows(t vt.Terminal) (*HistoryRows, error) {
	h := &HistoryRows{first: p.First, packed: string(p.Packed), styles: resolveStyles(t, p.Styles)}
	if p.Packed == nil {
		return h, nil
	}
	r := &blobReader{s: h.packed}
	n, err := r.rows()
	if err != nil {
		return h, err
	}
	h.wraps, h.pads = wrapFlags(p.Wraps, n), wrapFlags(p.Pads, n)
	h.starts = make([]uint32, 0, n)
	var row []packedCell
	for range n {
		start := uint32(r.pos)
		if row, err = r.row(len(h.styles), row); err != nil {
			return h, err
		}
		h.starts = append(h.starts, start)
	}
	return h, nil
}

// First is the number of the first line.
func (h *HistoryRows) First() int64 { return h.first }

// Len is how many lines h holds.
func (h *HistoryRows) Len() int { return len(h.starts) }

// Flags returns the soft-wrap and padding flags of line i.
func (h *HistoryRows) Flags(i int) (wrapped, padded bool) { return h.wraps[i], h.pads[i] }

// Read decodes line i into buf. The line is valid until buf is used again.
func (h *HistoryRows) Read(i int, buf *RowBuffer) uv.Line {
	r := blobReader{s: h.packed, pos: int(h.starts[i])}
	row, err := r.row(len(h.styles), buf.cells)
	if err != nil {
		return nil
	}
	buf.cells = row
	if buf.line == nil || cap(buf.line) < len(row) {
		buf.line = make(uv.Line, len(row))
	}
	buf.line = packedLine(row, h.styles, buf.line[:len(row)])
	return buf.line
}
