package snapshot

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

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
	grams       [32]uint64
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
	var foldStack [512]byte
	foldBuf := foldStack[:0]
	var tmpStack [64]byte
	for range n {
		start := uint32(r.pos)
		foldBuf, err = scanHistoryRow(r, len(h.styles), &h.grams, foldBuf[:0], tmpStack[:0])
		if err != nil {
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

func foldASCIIByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func addHistoryTrigram(mask *[32]uint64, a, b, c byte) {
	h := (uint32(a)*2654435761 ^ uint32(b)*2246822519 ^ uint32(c)*3266489917) >> 21
	mask[h>>6] |= 1 << (h & 63)
}

func queryHistoryGrams(q []byte) ([16]uint16, int) {
	var mask [32]uint64
	var bits [16]uint16
	n := 0
	for i := 0; i+2 < len(q); i++ {
		a, b, c := q[i], q[i+1], q[i+2]
		if a == ' ' && b == ' ' && c == ' ' {
			continue
		}
		h := (uint32(a)*2654435761 ^ uint32(b)*2246822519 ^ uint32(c)*3266489917) >> 21
		bit := uint64(1) << (h & 63)
		if mask[h>>6]&bit == 0 {
			mask[h>>6] |= bit
			if n < len(bits) {
				bits[n] = uint16(h)
				n++
			}
		}
	}
	return bits, n
}

func historyGramsMayMatch(mask *[32]uint64, bits *[16]uint16, n int) bool {
	for i := range n {
		h := bits[i]
		if mask[h>>6]&(1<<(h&63)) == 0 {
			return false
		}
	}
	return true
}

func appendFoldString(dst, tmp []byte, s string) []byte {
	tmp = append(tmp[:0], s...)
	return vt.AppendSearchFold(dst, tmp)
}

func scanHistoryRow(r *blobReader, nStyles int, grams *[32]uint64, foldBuf, tmp []byte) ([]byte, error) {
	width, err := r.uvarint()
	if err != nil {
		return foldBuf, err
	}
	kept, err := r.uvarint()
	if err != nil {
		return foldBuf, err
	}
	if kept > width {
		return foldBuf, fmt.Errorf("packed snapshot: row keeps %d cells of %d", kept, width)
	}
	if width > 1<<16 {
		return foldBuf, fmt.Errorf("packed snapshot: row of %d cells", width)
	}
	s := r.s
	for i := uint64(0); i < kept; {
		idx, err := r.uvarint()
		if err != nil {
			return foldBuf, err
		}
		if idx >= uint64(nStyles) {
			return foldBuf, fmt.Errorf("packed snapshot: style %d of %d", idx, nStyles)
		}
		run, err := r.uvarint()
		if err != nil {
			return foldBuf, err
		}
		if run == 0 || i+run > kept {
			return foldBuf, fmt.Errorf("packed snapshot: run of %d at cell %d of %d", run, i, kept)
		}
		rem := run
		for rem > 0 {
			if r.pos+1 < len(s) && s[r.pos] == 5 {
				b := s[r.pos+1]
				if b >= 0x20 && b < 0x7f {
					foldBuf = append(foldBuf, foldASCIIByte(b))
					r.pos += 2
					i++
					rem--
					continue
				}
			}
			hdr, err := r.uvarint()
			if err != nil {
				return foldBuf, err
			}
			n := int(hdr >> 2)
			cw := int(hdr & 3)
			if cw == 3 {
				w, err := r.uvarint()
				if err != nil {
					return foldBuf, err
				}
				cw = int(w)
			}
			content, err := r.take(n)
			if err != nil {
				return foldBuf, err
			}
			if holdsControl(content) {
				content, cw = " ", 1
			}
			if cw != 0 {
				switch {
				case len(content) == 0 || strings.HasPrefix(content, vt.SixelMarkerLead):
					foldBuf = append(foldBuf, ' ')
				case len(content) == 1 && content[0] < utf8.RuneSelf:
					foldBuf = append(foldBuf, foldASCIIByte(content[0]))
				default:
					foldBuf = appendFoldString(foldBuf, tmp, content)
				}
			}
			i++
			rem--
		}
	}
	if kept < width {
		trail := min(width-kept, 2)
		for range trail {
			foldBuf = append(foldBuf, ' ')
		}
	}
	if len(foldBuf) >= 3 {
		a, b := foldBuf[0], foldBuf[1]
		for k := 2; k < len(foldBuf); k++ {
			c := foldBuf[k]
			if a != ' ' || b != ' ' || c != ' ' {
				addHistoryTrigram(grams, a, b, c)
			}
			a, b = b, c
		}
	}
	return foldBuf, nil
}

// HistorySearcher searches packed HistoryRows pages without decoding cells or
// styles. Reuse one searcher across pages in the same search.
type HistorySearcher struct {
	qLong      []byte
	qBuf       [64]byte
	qLen       uint8
	fold       bool
	pad        bool
	gramBits   [16]uint16
	nGrams     int
	text       []byte
	cellOfByte []int32
	cols       []int32
}

// NewHistorySearcher returns a searcher for query.
func NewHistorySearcher(query string, caseSensitive bool) HistorySearcher {
	var s HistorySearcher
	var qStack [64]byte
	var fStack [64]byte
	q := append(qStack[:0], query...)
	folded := vt.AppendSearchFold(fStack[:0], q)
	src := q
	if !caseSensitive {
		src = folded
	}
	if len(src) <= len(s.qBuf) {
		copy(s.qBuf[:], src)
		s.qLen = uint8(len(src))
	} else {
		s.qLong = append([]byte(nil), src...)
	}
	s.fold = !caseSensitive
	s.pad = bytes.IndexByte(src, ' ') >= 0
	if !caseSensitive || utf8.Valid(q) {
		s.gramBits, s.nGrams = queryHistoryGrams(folded)
	}
	return s
}

func (s *HistorySearcher) querySlice() []byte {
	if s.qLong != nil {
		return s.qLong
	}
	return s.qBuf[:s.qLen]
}

func readPackedUvarint(s string, pos int) (uint64, int) {
	if pos < len(s) {
		if b := s[pos]; b < 0x80 {
			return uint64(b), pos + 1
		}
	}
	var v uint64
	var shift uint
	for pos < len(s) {
		b := s[pos]
		pos++
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			return v, pos
		}
		shift += 7
	}
	return v, pos
}

// Search scans lines [from, end) of h and calls fn with baseIndex+row and the
// half-open column span for each match. It stops and returns false when fn
// returns false.
func (s *HistorySearcher) Search(h *HistoryRows, from, end, baseIndex int, fn func(line, startCol, endCol int) bool) bool {
	q := s.querySlice()
	if h == nil || len(q) == 0 {
		return true
	}
	if from < 0 {
		from = 0
	}
	if end > len(h.starts) {
		end = len(h.starts)
	}
	if from >= end {
		return true
	}
	if s.nGrams > 0 && !historyGramsMayMatch(&h.grams, &s.gramBits, s.nGrams) {
		return true
	}
	packed := h.packed
	qLen := len(q)
	fold := s.fold
	pad := s.pad
	var textStack [512]byte
	var tmpStack [64]byte
	for rowIdx := from; rowIdx < end; rowIdx++ {
		pos := int(h.starts[rowIdx])
		width64, next := readPackedUvarint(packed, pos)
		kept64, pos := readPackedUvarint(packed, next)
		width, kept := int(width64), int(kept64)
		need := kept
		if pad {
			need = width
		}
		var text []byte
		if need <= len(textStack) {
			text = textStack[:0]
		} else {
			if cap(s.text) < need {
				s.text = make([]byte, 0, need)
			}
			text = s.text[:0]
		}
		ascii := true
		var cellOfByte []int32
		var cols []int32
		for col := 0; col < kept; {
			_, pos = readPackedUvarint(packed, pos)
			var run64 uint64
			run64, pos = readPackedUvarint(packed, pos)
			rem := int(run64)
			if ascii && rem > 0 && pos+rem*2 <= len(packed) {
				startLen := len(text)
				text = text[:startLen+rem]
				n := startLen
				for rem > 0 && packed[pos] == 5 {
					b := packed[pos+1]
					if b < 0x20 || b >= 0x7f {
						break
					}
					if fold && b >= 'A' && b <= 'Z' {
						b += 'a' - 'A'
					}
					text[n] = b
					n++
					pos += 2
					col++
					rem--
				}
				text = text[:n]
			}
			for rem > 0 {
				var hdr uint64
				hdr, pos = readPackedUvarint(packed, pos)
				n := int(hdr >> 2)
				cw := int(hdr & 3)
				if cw == 3 {
					var w uint64
					w, pos = readPackedUvarint(packed, pos)
					cw = int(w)
				}
				content := packed[pos : pos+n]
				pos += n
				if holdsControl(content) {
					content, cw = " ", 1
				}
				if ascii {
					if cw == 1 && len(content) == 1 && content[0] < utf8.RuneSelf {
						b := content[0]
						if fold {
							b = foldASCIIByte(b)
						}
						text = append(text, b)
						col++
						rem--
						continue
					}
					ascii = false
					cols = s.cols[:0]
					cellOfByte = s.cellOfByte[:0]
					for k := range len(text) {
						cols = append(cols, int32(k))
						cellOfByte = append(cellOfByte, int32(k))
					}
				}
				if cw != 0 {
					k := int32(len(cols))
					cols = append(cols, int32(col))
					switch {
					case len(content) == 0 || strings.HasPrefix(content, vt.SixelMarkerLead):
						text = append(text, ' ')
					case len(content) == 1 && content[0] < utf8.RuneSelf:
						b := content[0]
						if fold {
							b = foldASCIIByte(b)
						}
						text = append(text, b)
					case fold:
						text = appendFoldString(text, tmpStack[:0], content)
					default:
						text = append(text, content...)
					}
					for len(cellOfByte) < len(text) {
						cellOfByte = append(cellOfByte, k)
					}
				}
				col++
				rem--
			}
		}
		if ascii {
			if pad && kept < width {
				startLen := len(text)
				text = text[:startLen+(width-kept)]
				for k := startLen; k < len(text); k++ {
					text[k] = ' '
				}
			}
			for at := 0; ; {
				idx := bytes.Index(text[at:], q)
				if idx < 0 {
					break
				}
				start := at + idx
				at = start + qLen
				if !fn(baseIndex+rowIdx, start, at) {
					return false
				}
			}
			continue
		}
		if pad && kept < width {
			for col := kept; col < width; col++ {
				k := int32(len(cols))
				cols = append(cols, int32(col))
				text = append(text, ' ')
				cellOfByte = append(cellOfByte, k)
			}
		}
		endCol := kept
		if pad {
			endCol = width
		}
		cols = append(cols, int32(endCol))
		s.cols, s.cellOfByte = cols, cellOfByte
		for at := 0; ; {
			idx := bytes.Index(text[at:], q)
			if idx < 0 {
				break
			}
			start := at + idx
			at = start + qLen
			if !fn(baseIndex+rowIdx, int(cols[cellOfByte[start]]), int(cols[cellOfByte[at-1]+1])) {
				return false
			}
		}
	}
	return true
}
