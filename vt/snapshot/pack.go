package snapshot

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

// PackedFormatVersion names the packed layout below. Bump it with any change
// to what pack writes or walkPacked reads: saved pane history
// (scrollback_persist.go) stores packed rows on disk and takes its version
// from this one.
const PackedFormatVersion = 1

func (c *CellState) isBlank() bool {
	return c.Content == " " && c.Width == 1 && c.StyleState == StyleState{}
}

// Pack moves the snapshot's cells into their packed form, if they are not
// there already. Only the cell grids move; every scalar field stays where the
// older reader expects it. The style table holds at most 4 MiB of link
// addresses. A cell whose link does not fit is packed without it.
func (st *State) Pack() {
	if st == nil || st.Packed() {
		return
	}
	p := newRowPacker()
	st.PackedScreen = p.pack(st.Screen)
	st.PackedScrollback = p.pack(st.Scrollback)
	st.PackedMain = p.pack(st.MainScreen)
	st.Styles = p.styles
	st.Screen, st.Scrollback, st.MainScreen = nil, nil, nil
}

// DropLinks takes the link off every cell, for a state that is too large to
// send with them.
func (st *State) DropLinks() {
	if st == nil {
		return
	}
	for i := range st.Styles {
		st.Styles[i].LinkURL, st.Styles[i].LinkParams = "", ""
	}
	for _, rows := range [][][]CellState{st.Screen, st.Scrollback, st.MainScreen} {
		for _, row := range rows {
			for x := range row {
				row[x].LinkURL, row[x].LinkParams = "", ""
			}
		}
	}
}

// Packed reports whether the cells are in the packed form. The style table is
// never empty on a packed snapshot, since index zero is always the default.
func (st *State) Packed() bool {
	return len(st.Styles) > 0
}

// Unpack restores the cell grids from the packed form, for a reader that wants
// Screen, Scrollback and MainScreen as cells. Apply does not need
// it. A malformed blob is an error.
func (st *State) Unpack() error {
	if st == nil || !st.Packed() {
		return nil
	}
	var err error
	if st.Screen, err = unpackRows(st.PackedScreen, st.Styles); err != nil {
		return err
	}
	if st.Scrollback, err = unpackRows(st.PackedScrollback, st.Styles); err != nil {
		return err
	}
	if st.MainScreen, err = unpackRows(st.PackedMain, st.Styles); err != nil {
		return err
	}
	st.PackedScreen, st.PackedScrollback, st.PackedMain, st.Styles = nil, nil, nil, nil
	return nil
}

// CheckPacked reports whether every packed grid decodes, without keeping the
// cells. A client runs it on receipt, so a malformed snapshot fails the
// request instead of being applied up to its first bad byte. A state that is
// not packed passes.
func (st *State) CheckPacked() error {
	if st == nil || !st.Packed() {
		return nil
	}
	for _, blob := range [][]byte{st.PackedScreen, st.PackedScrollback, st.PackedMain} {
		if err := checkPackedBytes(blob, len(st.Styles)); err != nil {
			return err
		}
	}
	return nil
}

const maxPackedLinks = 4 << 20

type byteReader struct {
	b   []byte
	pos int
}

func (r *byteReader) uvarint() (uint64, error) {
	if r.pos < len(r.b) {
		if b := r.b[r.pos]; b < 0x80 {
			r.pos++
			return uint64(b), nil
		}
	}
	var v uint64
	var shift uint
	for i := 0; ; i++ {
		if r.pos >= len(r.b) {
			return 0, fmt.Errorf("packed snapshot: truncated at byte %d", r.pos)
		}
		b := r.b[r.pos]
		r.pos++
		if i == binary.MaxVarintLen64 {
			return 0, fmt.Errorf("packed snapshot: varint overflow at byte %d", r.pos)
		}
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			return v, nil
		}
		shift += 7
	}
}

func (r *byteReader) take(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.b) {
		return nil, fmt.Errorf("packed snapshot: %d bytes wanted at byte %d of %d", n, r.pos, len(r.b))
	}
	s := r.b[r.pos : r.pos+n]
	r.pos += n
	return s, nil
}

func checkPackedBytes(blob []byte, nStyles int) error {
	if blob == nil {
		return nil
	}
	r := byteReader{b: blob}
	nrows, err := r.uvarint()
	if err != nil {
		return err
	}
	if nrows > uint64(len(blob)) {
		return fmt.Errorf("packed snapshot: %d rows in %d bytes", nrows, len(blob))
	}
	for range int(nrows) {
		width, err := r.uvarint()
		if err != nil {
			return err
		}
		kept, err := r.uvarint()
		if err != nil {
			return err
		}
		if kept > width {
			return fmt.Errorf("packed snapshot: row keeps %d cells of %d", kept, width)
		}
		if width > 1<<16 {
			return fmt.Errorf("packed snapshot: row of %d cells", width)
		}
		for i := uint64(0); i < kept; {
			idx, err := r.uvarint()
			if err != nil {
				return err
			}
			if idx >= uint64(nStyles) {
				return fmt.Errorf("packed snapshot: style %d of %d", idx, nStyles)
			}
			run, err := r.uvarint()
			if err != nil {
				return err
			}
			if run == 0 || i+run > kept {
				return fmt.Errorf("packed snapshot: run of %d at cell %d of %d", run, i, kept)
			}
			rem := int(run)
			for rem > 0 {
				if r.pos+2 <= len(blob) && blob[r.pos] == 5 {
					r.pos += 2
					i++
					rem--
					continue
				}
				hdr, err := r.uvarint()
				if err != nil {
					return err
				}
				n := int(hdr >> 2)
				cw := int(hdr & 3)
				if cw == 3 {
					if _, err := r.uvarint(); err != nil {
						return err
					}
				}
				if _, err := r.take(n); err != nil {
					return err
				}
				i++
				rem--
			}
		}
	}
	return nil
}

type packedRowSpan struct {
	start, end uint32
	extent     int32
}

func scanPackedRows(blob []byte, zeroStyle []bool) ([]packedRowSpan, error) {
	if blob == nil {
		return nil, nil
	}
	r := byteReader{b: blob}
	nrows, err := r.uvarint()
	if err != nil {
		return nil, err
	}
	if nrows > uint64(len(blob)) {
		return nil, fmt.Errorf("packed snapshot: %d rows in %d bytes", nrows, len(blob))
	}
	spans := make([]packedRowSpan, int(nrows))
	nStyles := uint64(len(zeroStyle))
	for rowIdx := range spans {
		rowStart := r.pos
		width, err := r.uvarint()
		if err != nil {
			return nil, err
		}
		kept, err := r.uvarint()
		if err != nil {
			return nil, err
		}
		if kept > width {
			return nil, fmt.Errorf("packed snapshot: row keeps %d cells of %d", kept, width)
		}
		if width > 1<<16 {
			return nil, fmt.Errorf("packed snapshot: row of %d cells", width)
		}
		extent := 0
		for i := uint64(0); i < kept; {
			idx, err := r.uvarint()
			if err != nil {
				return nil, err
			}
			if idx >= nStyles {
				return nil, fmt.Errorf("packed snapshot: style %d of %d", idx, len(zeroStyle))
			}
			run, err := r.uvarint()
			if err != nil {
				return nil, err
			}
			if run == 0 || i+run > kept {
				return nil, fmt.Errorf("packed snapshot: run of %d at cell %d of %d", run, i, kept)
			}
			isZero := zeroStyle[idx]
			rem := int(run)
			for rem > 0 {
				if r.pos+2 <= len(blob) && blob[r.pos] == 5 {
					ch := blob[r.pos+1]
					r.pos += 2
					if !isZero || (ch != ' ' && ch >= 0x20 && ch != 0x7f) {
						extent = int(i) + 1
					}
					i++
					rem--
					continue
				}
				hdr, err := r.uvarint()
				if err != nil {
					return nil, err
				}
				n := int(hdr >> 2)
				cw := int(hdr & 3)
				if cw == 3 {
					w, err := r.uvarint()
					if err != nil {
						return nil, err
					}
					cw = int(w)
				}
				content, err := r.take(n)
				if err != nil {
					return nil, err
				}
				if holdsControlBytes(content) {
					if !isZero {
						extent = int(i) + 1
					}
				} else if !isZero || (len(content) > 0 && !(len(content) == 1 && content[0] == ' ')) {
					extent = int(i) + max(cw, 1)
				}
				i++
				rem--
			}
		}
		spans[rowIdx] = packedRowSpan{
			start:  uint32(rowStart),
			end:    uint32(r.pos),
			extent: int32(extent),
		}
	}
	return spans, nil
}

type rowPacker struct {
	index  map[StyleState]uint32
	styles []StyleState
	links  int
}

func newRowPacker() *rowPacker {
	return &rowPacker{index: map[StyleState]uint32{{}: 0}, styles: []StyleState{{}}}
}

func (p *rowPacker) styleIndex(s StyleState) uint32 {
	if i, ok := p.index[s]; ok {
		return i
	}
	if n := len(s.LinkURL) + len(s.LinkParams); n > 0 {
		if p.links+n > maxPackedLinks {
			s.LinkURL, s.LinkParams = "", ""
			return p.styleIndex(s)
		}
		p.links += n
	}
	i := uint32(len(p.styles))
	p.styles = append(p.styles, s)
	p.index[s] = i
	return i
}

func (p *rowPacker) pack(rows [][]CellState) []byte {
	if rows == nil {
		return nil
	}
	b := newPackedRows(64 + len(rows)*32)
	for _, row := range rows {
		b.add(p, row)
	}
	return b.blob()
}

func (p *rowPacker) appendRow(buf []byte, row []CellState) []byte {
	kept := len(row)
	for kept > 0 && row[kept-1].isBlank() {
		kept--
	}
	buf = binary.AppendUvarint(buf, uint64(len(row)))
	buf = binary.AppendUvarint(buf, uint64(kept))
	for i := 0; i < kept; {
		style := row[i].StyleState
		j := i + 1
		for j < kept && row[j].StyleState == style {
			j++
		}
		buf = binary.AppendUvarint(buf, uint64(p.styleIndex(style)))
		buf = binary.AppendUvarint(buf, uint64(j-i))
		for _, c := range row[i:j] {
			w := max(c.Width, 0)
			code := uint64(w)
			if w > 2 {
				code = 3
			}
			buf = binary.AppendUvarint(buf, uint64(len(c.Content))<<2|code)
			if code == 3 {
				buf = binary.AppendUvarint(buf, uint64(w))
			}
			buf = append(buf, c.Content...)
		}
		i = j
	}
	return buf
}

type packedRows struct {
	rows int
	buf  []byte
}

func newPackedRows(capacity int) packedRows {
	buf := make([]byte, binary.MaxVarintLen64, binary.MaxVarintLen64+capacity)
	return packedRows{buf: buf}
}

func (b *packedRows) add(p *rowPacker, row []CellState) {
	b.rows++
	b.buf = p.appendRow(b.buf, row)
}

func (b *packedRows) blob() []byte {
	var count [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(count[:], uint64(b.rows))
	start := binary.MaxVarintLen64 - n
	copy(b.buf[start:], count[:n])
	return b.buf[start:]
}

type packedCell struct {
	content string
	width   int
	style   uint32
}

var packedBlank = packedCell{content: " ", width: 1}

func holdsControl(s string) bool {
	if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
		return false
	}
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b < 0x20 || b == 0x7f {
				return true
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r < 0xa0 || (r == utf8.RuneError && size == 1) {
			return true
		}
		i += size
	}
	return false
}

func holdsControlBytes(s []byte) bool {
	if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
		return false
	}
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b < 0x20 || b == 0x7f {
				return true
			}
			i++
			continue
		}
		r, size := utf8.DecodeRune(s[i:])
		if r < 0xa0 || (r == utf8.RuneError && size == 1) {
			return true
		}
		i += size
	}
	return false
}

func safeLink(url, params string) (string, string) {
	if holdsControl(url) || holdsControl(params) {
		return "", ""
	}
	return url, params
}

func walkPacked(blob []byte, nStyles int, fn func(y int, cells []packedCell) error) error {
	if blob == nil {
		return nil
	}
	r := &blobReader{s: string(blob)}
	nrows, err := r.rows()
	if err != nil {
		return err
	}
	var row []packedCell
	for y := range nrows {
		if row, err = r.row(nStyles, row); err != nil {
			return err
		}
		if err := fn(y, row); err != nil {
			return err
		}
	}
	return nil
}

func (r *blobReader) rows() (int, error) {
	nrows, err := r.uvarint()
	if err != nil {
		return 0, err
	}
	if nrows > uint64(len(r.s)) {
		return 0, fmt.Errorf("packed snapshot: %d rows in %d bytes", nrows, len(r.s))
	}
	return int(nrows), nil
}

func (r *blobReader) row(nStyles int, row []packedCell) ([]packedCell, error) {
	width, err := r.uvarint()
	if err != nil {
		return row, err
	}
	kept, err := r.uvarint()
	if err != nil {
		return row, err
	}
	if kept > width {
		return row, fmt.Errorf("packed snapshot: row keeps %d cells of %d", kept, width)
	}
	if width > 1<<16 {
		return row, fmt.Errorf("packed snapshot: row of %d cells", width)
	}
	if uint64(cap(row)) < width {
		row = make([]packedCell, width)
	}
	row = row[:width]
	for i := uint64(0); i < kept; {
		idx, err := r.uvarint()
		if err != nil {
			return row, err
		}
		if idx >= uint64(nStyles) {
			return row, fmt.Errorf("packed snapshot: style %d of %d", idx, nStyles)
		}
		run, err := r.uvarint()
		if err != nil {
			return row, err
		}
		if run == 0 || i+run > kept {
			return row, fmt.Errorf("packed snapshot: run of %d at cell %d of %d", run, i, kept)
		}
		for range run {
			hdr, err := r.uvarint()
			if err != nil {
				return row, err
			}
			n := int(hdr >> 2)
			cw := int(hdr & 3)
			if cw == 3 {
				w, err := r.uvarint()
				if err != nil {
					return row, err
				}
				cw = int(w)
			}
			content, err := r.take(n)
			if err != nil {
				return row, err
			}
			if holdsControl(content) {
				content, cw = " ", 1
			}
			row[i] = packedCell{content: content, width: cw, style: uint32(idx)}
			i++
		}
	}
	for i := kept; i < width; i++ {
		row[i] = packedBlank
	}
	return row, nil
}

func packedRowCount(blob []byte) int {
	if blob == nil {
		return 0
	}
	r := byteReader{b: blob}
	n, err := r.uvarint()
	if err != nil {
		return 0
	}
	return int(n)
}

func unpackRows(blob []byte, styles []StyleState) ([][]CellState, error) {
	if blob == nil {
		return nil, nil
	}
	rows := make([][]CellState, 0, packedRowCount(blob))
	err := walkPacked(blob, len(styles), func(_ int, cells []packedCell) error {
		row := make([]CellState, len(cells))
		for x, pc := range cells {
			row[x] = CellState{Content: pc.content, Width: pc.width, StyleState: styles[pc.style]}
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

type blobReader struct {
	s   string
	pos int
}

func (r *blobReader) uvarint() (uint64, error) {
	if r.pos < len(r.s) {
		if b := r.s[r.pos]; b < 0x80 {
			r.pos++
			return uint64(b), nil
		}
	}
	var v uint64
	var shift uint
	for i := 0; ; i++ {
		if r.pos >= len(r.s) {
			return 0, fmt.Errorf("packed snapshot: truncated at byte %d", r.pos)
		}
		b := r.s[r.pos]
		r.pos++
		if i == binary.MaxVarintLen64 {
			return 0, fmt.Errorf("packed snapshot: varint overflow at byte %d", r.pos)
		}
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			return v, nil
		}
		shift += 7
	}
}

func (r *blobReader) take(n int) (string, error) {
	if n < 0 || r.pos+n > len(r.s) {
		return "", fmt.Errorf("packed snapshot: %d bytes wanted at byte %d of %d", n, r.pos, len(r.s))
	}
	s := r.s[r.pos : r.pos+n]
	r.pos += n
	return s, nil
}
