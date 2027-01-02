package vt

import (
	"encoding/binary"
	"image/color"
	"reflect"
	"slices"
	"sync"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// DefaultScrollbackSize is the default number of lines to keep in the
// scrollback buffer.
const DefaultScrollbackSize = 10000

// Scrollback is the ring of lines that have scrolled off the top of the
// screen. Lines share 256-line chunks. The newest chunks stay uncompressed.
//
// Lines are stored encoded, not as uv.Line. A uv.Cell is 112 bytes: a string
// header, three colour interfaces, a link of two strings and an int width. A
// scrollback line kept in that form costs terminal width times 112 bytes no
// matter what is on it, so at the default 10000 lines a 207-column pane held
// 232 MB the moment its ring filled, and the daemon and every attached client
// each held their own copy. An earlier packing brought a cell down to 24
// bytes, which is still 24 bytes for a plain letter: the same text as UTF-8
// is one byte.
//
// So a line is stored as the bytes of its text, with a style or a link
// written once where it changes rather than once per cell; see encodeLine.
// A plain line of a build log costs its length in bytes. A line is stored
// only up to its last cell that is not blank, and the ring's slice of
// chunks grows as lines arrive rather than being allocated at the
// ring's capacity, so a pane that has printed nothing holds nothing. Reads
// decode back to uv.Line, padded to the width the line had, through a small
// cache so a render of a scrolled pane, which asks for the same line once
// per column, decodes each line once.
//
// The ring keeps at most 8 MiB of link addresses. Past that the oldest lines
// lose their links and keep their text.
type Scrollback struct {
	chunks     []sbChunk
	headOff    int
	length     int
	maxLines   int
	onTrim     func(int)
	customTrim bool
	holdTrims  bool
	heldTrims  int
	discard    bool
	base       int64
	epoch      uint64

	colors   []color.Color
	colorIdx map[color.Color]uint32

	lineLinks []uv.Link
	rowLinks  int
	linkRows  []linkRow
	linkBytes int
	stored    int64

	spareEnds  []uint32
	spareWraps []rowFlag

	cacheMu     sync.Mutex
	cache       map[int]uv.Line
	cacheGen    uint64
	cacheCells  int
	decompBuf   []byte
	decompEnds  *[sbChunkLines]uint32
	decompChunk int
	decompGen   uint64
	decodeCtx   *sbDecodeCtx
	gen         uint64
}

type sbStyleCacheEntry struct {
	st   packedStyle
	uvs  uv.Style
	used bool
}

type sbRuneCacheEntry struct {
	r rune
	s string
}

type sbGraphemeCacheEntry struct {
	s    string
	used bool
}

type sbDecodeCtx struct {
	styles    [16]sbStyleCacheEntry
	runes     [64]sbRuneCacheEntry
	links     [8]snapLinkCacheEntry
	graphemes [16]sbGraphemeCacheEntry
}

var blankUVCells = func() [256]uv.Cell {
	var a [256]uv.Cell
	for i := range a {
		a[i] = uv.EmptyCell
	}
	return a
}()

//go:noinline
func fillBlankUV(dst uv.Line) {
	for len(dst) > 0 {
		n := copy(dst, blankUVCells[:])
		dst = dst[n:]
	}
}

type sbChunk struct {
	data       []byte
	ends       []uint32
	wraps      []rowFlag
	gramMask   *[32]uint64
	rawLen     int
	dataLen    uint32
	lines      uint16
	compressed bool
}

func (c *sbChunk) lineCount() int {
	return int(c.lines)
}

func (c *sbChunk) flagAt(li int) rowFlag {
	if li < len(c.wraps) {
		return c.wraps[li]
	}
	return 0
}

func (c *sbChunk) ensureWraps(n int, spare *[]rowFlag) {
	if n <= len(c.wraps) {
		return
	}
	oldLen := len(c.wraps)
	if cap(c.wraps) < n {
		var next []rowFlag
		if spare != nil && *spare != nil && cap(*spare) >= n {
			next = (*spare)[:n]
			*spare = nil
			clear(next[oldLen:n])
		} else {
			next = make([]rowFlag, n, sbChunkLines)
		}
		copy(next, c.wraps)
		c.wraps = next
		return
	}
	c.wraps = c.wraps[:n]
	clear(c.wraps[oldLen:n])
}

//go:noinline
func (c *sbChunk) setFlag(li int, f rowFlag) {
	if f == 0 && li >= len(c.wraps) {
		return
	}
	if li >= len(c.wraps) {
		oldLen := len(c.wraps)
		if cap(c.wraps) <= li {
			next := make([]rowFlag, li+1, sbChunkLines)
			copy(next, c.wraps)
			c.wraps = next
		} else {
			c.wraps = c.wraps[:li+1]
			clear(c.wraps[oldLen:li])
		}
	}
	c.wraps[li] = f
}

func unpackEnds(dst []uint32, packed []byte, n int) []uint32 {
	dst = dst[:n]
	var sum uint32
	pos := 0
	for i := range n {
		b := packed[pos]
		if b < 0x80 {
			sum += uint32(b)
			pos++
		} else {
			d, k := binary.Uvarint(packed[pos:])
			sum += uint32(d)
			pos += k
		}
		dst[i] = sum
	}
	return dst
}

const (
	sbChunkShift = 8
	sbChunkLines = 1 << sbChunkShift
	sbChunkMask  = sbChunkLines - 1
	sbHotChunks  = 1
)

const internCap = 1 << 20

const (
	maxStoredLinkURL    = 2083
	maxStoredLinkParams = 256
)

const maxRingLinks = 8 << 20

type linkRow struct {
	row   int64
	bytes int
}

const cacheCap = 256

const cacheCellCap = 1 << 16

const (
	sbStyle    = 0xFF
	sbLink     = 0xFE
	sbCell     = 0xFD
	sbGrapheme = 0xFC
	sbEmpty    = 0xFB
	sbSpaces   = 0xFA
)

const (
	colorTagBits = 3
	colorTagMask = 1<<colorTagBits - 1

	colorNil      = 0
	colorBasic    = 1
	colorIndexed  = 2
	colorTrue     = 3
	colorRGB      = 4
	colorInterned = 5
)

type packedStyle struct {
	fg, bg, ul uint32
	attrs      uint8
	underline  uint8
}

// NewScrollback creates a scrollback ring of maxLines lines. Zero or less
// means DefaultScrollbackSize.
func NewScrollback(maxLines int) *Scrollback {
	if maxLines <= 0 {
		maxLines = DefaultScrollbackSize
	}
	return &Scrollback{maxLines: maxLines, decompChunk: -1}
}

// SetOnTrim sets a callback that fires when the ring overwrites oldest lines.
func (sb *Scrollback) SetOnTrim(fn func(int)) {
	sb.onTrim = fn
	sb.customTrim = true
}

func (sb *Scrollback) setDefaultOnTrim(fn func(int)) {
	sb.onTrim = fn
	sb.customTrim = false
}

// PushLine stores a copy of line as the newest scrollback line. The caller
// keeps line and may go on writing to it: nothing here aliases it.
func (sb *Scrollback) PushLine(line uv.Line) {
	if len(line) == 0 {
		return
	}

	n := len(line)
	for n > 0 && isBlankCell(&line[n-1]) {
		n--
	}
	sb.push(line[:n], len(line))
}

// PushBlankLine stores a blank line of the given width as the newest
// scrollback line: what a row of the screen that nothing has written holds.
func (sb *Scrollback) PushBlankLine(width int) {
	if width <= 0 {
		return
	}
	sb.push(nil, width)
}

// Discard empties the ring and makes it drop every line pushed from now on,
// before the line is encoded. It is for an emulator whose history nobody
// reads: tuios gui-bridge runs one per pane only to follow titles, folders
// and modes, and its renderer keeps the history. Encoding each line that
// scrolled off was about a third of that process's work under a flood.
func (sb *Scrollback) Discard() {
	sb.Clear()
	sb.discard = true
}

func (sb *Scrollback) push(cells uv.Line, width int) {
	sb.pushFlagged(cells, width, 0)
}

func (sb *Scrollback) pushFlagged(cells uv.Line, width int, f rowFlag) {
	if sb.discarded() {
		return
	}
	c := sb.tailChunk()
	c.data = sb.encodeLine(c.data, cells, width)
	sb.finishPush(c, f)
}

func (sb *Scrollback) pushCells(cells []cell, plain bool, tab *cellTables, width int, f rowFlag) {
	if sb.discarded() {
		return
	}
	c := sb.tailChunk()
	if plain {
		if width < 0x80 {
			c.data = append(c.data, byte(width))
		} else {
			c.data = binary.AppendUvarint(c.data, uint64(width))
		}
		n := len(c.data)
		c.data = slices.Grow(c.data, len(cells))[:n+len(cells)]
		dst := c.data[n:]
		for k, cell := range cells {
			dst[k] = byte(cell.r ^ runeBias)
		}
	} else {
		c.data = sb.encodeCells(c.data, cells, tab, width)
	}
	sb.finishPush(c, f)
}

func (sb *Scrollback) discarded() bool {
	if !sb.discard {
		return false
	}
	sb.base++
	if sb.holdTrims {
		sb.heldTrims++
	} else if sb.onTrim != nil {
		sb.onTrim(1)
	}
	return true
}

var sbDataPool = sync.Pool{
	New: func() any { return new([]byte) },
}

func (sb *Scrollback) tailChunk() *sbChunk {
	if n := len(sb.chunks); n > 0 && sb.chunks[n-1].lineCount() < sbChunkLines {
		last := &sb.chunks[n-1]
		if last.compressed {
			last.decompressInPlace()
		}
		return last
	}
	var nc sbChunk
	if sb.spareEnds != nil {
		nc.ends = sb.spareEnds[:0]
		sb.spareEnds = nil
	}
	if n := len(sb.chunks); n >= 2 {
		prev := &sb.chunks[n-1]
		hint := len(prev.data)
		if prev.compressed {
			hint = int(prev.dataLen)
		}
		if hint > 0 && hint <= 1<<20 {
			need := hint + sbChunkLines + 64
			sp := sbDataPool.Get().(*[]byte)
			if cap(*sp) >= need {
				nc.data = (*sp)[:0]
				*sp = nil
				sbDataPool.Put(sp)
			} else {
				sbDataPool.Put(sp)
				nc.data = make([]byte, 0, need)
			}
		}
		if nc.ends == nil {
			nc.ends = make([]uint32, 0, sbChunkLines)
		}
	}
	sb.chunks = append(sb.chunks, nc)
	if ci := len(sb.chunks) - 1 - sbHotChunks; ci >= 0 {
		sb.chunks[ci].compress(&sb.spareEnds)
	}
	return &sb.chunks[len(sb.chunks)-1]
}

func (sb *Scrollback) finishPush(c *sbChunk, f rowFlag) {
	li := int(c.lines)
	c.ends = append(c.ends, uint32(len(c.data)))
	c.lines++
	if f != 0 {
		c.setFlag(li, f)
	}
	sb.length++
	sb.stored++
	sb.gen++
	if sb.length > sb.maxLines {
		sb.dropOldest(1)
	}
	if sb.rowLinks > 0 || len(sb.linkRows) > 0 {
		sb.boundLinks()
	}
}

func (sb *Scrollback) boundLinks() {
	if sb.rowLinks > 0 {
		sb.linkRows = append(sb.linkRows, linkRow{row: sb.stored - 1, bytes: sb.rowLinks})
		sb.linkBytes += sb.rowLinks
		sb.rowLinks = 0
	}
	held := sb.stored - int64(sb.length+sb.headOff)
	gone := 0
	for gone < len(sb.linkRows) && sb.linkRows[gone].row < held {
		sb.linkBytes -= sb.linkRows[gone].bytes
		gone++
	}
	sb.linkRows = sb.linkRows[gone:]
	if sb.linkBytes <= maxRingLinks {
		return
	}
	strip := 0
	for sb.linkBytes > maxRingLinks || sb.linkBytes > maxRingLinks/2 && strip < len(sb.linkRows)-1 {
		sb.linkBytes -= sb.linkRows[strip].bytes
		strip++
	}
	for rows := sb.linkRows[:strip]; len(rows) > 0; {
		first := int(rows[0].row - held)
		ci, last := first>>sbChunkShift, first
		for len(rows) > 0 && int(rows[0].row-held)>>sbChunkShift == ci {
			last = int(rows[0].row - held)
			rows = rows[1:]
		}
		sb.chunks[ci].stripLinks(first&sbChunkMask, last&sbChunkMask)
	}
	sb.linkRows = sb.linkRows[strip:]
	sb.gen++
}

//go:noinline
func (sb *Scrollback) forgetNewestLinks(n int) {
	sb.stored -= int64(n)
	for k := len(sb.linkRows); k > 0 && sb.linkRows[k-1].row >= sb.stored; k-- {
		sb.linkBytes -= sb.linkRows[k-1].bytes
		sb.linkRows = sb.linkRows[:k-1]
	}
}

func (c *sbChunk) stripLinks(first, last int) {
	packed := c.compressed
	c.decompressInPlace()
	out := make([]byte, 0, len(c.data)/4)
	ends := make([]uint32, 0, sbChunkLines)
	for li := range c.ends {
		start, end := c.lineRange(li)
		if line := c.data[start:end]; li < first || li > last {
			out = append(out, line...)
		} else {
			out = appendWithoutLinks(out, line)
		}
		ends = append(ends, uint32(len(out)))
	}
	c.data, c.ends = out, ends
	if packed {
		c.compress(nil)
	}
}

func appendWithoutLinks(out, data []byte) []byte {
	_, i := lineWidth(data)
	if i <= 0 {
		return append(out, data...)
	}
	out = append(out, data[:i]...)
	for i < len(data) {
		var next int
		var ok bool
		switch data[i] {
		case sbStyle:
			_, next, ok = readStyle(data, i+1)
		case sbLink:
			next, ok = skipLink(data, i+1)
		case sbCell:
			next, ok = skipContent(data, i+2)
		case sbSpaces:
			next, ok = i+2, i+2 <= len(data)
		default:
			next, ok = skipContent(data, i)
		}
		if !ok {
			return out
		}
		if data[i] != sbLink {
			out = append(out, data[i:next]...)
		}
		i = next
	}
	return out
}

func (sb *Scrollback) dropOldest(n int) {
	sb.length -= n
	sb.headOff += n
	if sb.length == 0 {
		sb.chunks = sb.chunks[:0]
		sb.headOff = 0
	} else if dropChunks := sb.headOff >> sbChunkShift; dropChunks > 0 {
		if sb.spareEnds == nil && cap(sb.chunks[0].ends) == sbChunkLines {
			sb.spareEnds = sb.chunks[0].ends[:0]
		}
		if sb.spareWraps == nil && cap(sb.chunks[0].wraps) == sbChunkLines {
			sb.spareWraps = sb.chunks[0].wraps[:0]
		}
		for k := range dropChunks {
			if !sb.chunks[k].compressed && cap(sb.chunks[k].data) >= 4096 && cap(sb.chunks[k].data) <= 1<<20 {
				sp := sbDataPool.Get().(*[]byte)
				*sp = sb.chunks[k].data[:0]
				sbDataPool.Put(sp)
			}
		}
		remain := len(sb.chunks) - dropChunks
		copy(sb.chunks, sb.chunks[dropChunks:])
		clear(sb.chunks[remain:])
		sb.chunks = sb.chunks[:remain]
		sb.headOff &= sbChunkMask
	}
	sb.base += int64(n)
	if sb.holdTrims {
		sb.heldTrims += n
	} else if sb.onTrim != nil {
		sb.onTrim(n)
	}
}

func (c *sbChunk) compress(spare *[]uint32) {
	if c.compressed || len(c.data) == 0 {
		return
	}
	rawDataLen := len(c.data)
	var buf [sbChunkLines * binary.MaxVarintLen32]byte
	n := 0
	var prev uint32
	for _, end := range c.ends {
		d := end - prev
		if d < 0x80 {
			buf[n] = byte(d)
			n++
		} else {
			n += binary.PutUvarint(buf[n:], uint64(d))
		}
		prev = end
	}
	c.data = append(c.data, buf[:n]...)
	if comp := lz4Compress(c.data); comp != nil {
		old := c.data
		c.rawLen = len(old)
		c.dataLen = uint32(rawDataLen)
		c.data = comp
		c.compressed = true
		if spare != nil && *spare == nil && cap(c.ends) == sbChunkLines {
			*spare = c.ends[:0]
		}
		c.ends = nil
		if cap(old) >= 4096 && cap(old) <= 1<<20 {
			sp := sbDataPool.Get().(*[]byte)
			*sp = old[:0]
			sbDataPool.Put(sp)
		}
		return
	}
	c.data = c.data[:rawDataLen]
	if cap(c.data)-len(c.data) > cap(c.data)/4 {
		c.data = slices.Clip(append([]byte(nil), c.data...))
	}
}

func (c *sbChunk) decompressInPlace() {
	c.gramMask = nil
	if !c.compressed {
		return
	}
	full := lz4Decompress(nil, c.data, c.rawLen)
	c.ends = unpackEnds(make([]uint32, c.lines, sbChunkLines), full[c.dataLen:], int(c.lines))
	c.data = full[:c.dataLen]
	c.rawLen = 0
	c.dataLen = 0
	c.compressed = false
}

func (c *sbChunk) lineRange(li int) (uint32, uint32) {
	end := c.ends[li]
	if li == 0 {
		return 0, end
	}
	return c.ends[li-1], end
}

//go:noinline
func (sb *Scrollback) locate(index int) (ci, li int) {
	pos := sb.headOff + index
	return pos >> sbChunkShift, pos & sbChunkMask
}

func (sb *Scrollback) chunkRaw(ci int, decBuf []byte, endsBuf []uint32, decChunk *int) ([]byte, []uint32, []byte) {
	c := &sb.chunks[ci]
	if !c.compressed {
		return c.data, c.ends, decBuf
	}
	if *decChunk == ci {
		return decBuf[:c.dataLen], endsBuf[:c.lines], decBuf
	}
	decBuf = lz4Decompress(decBuf, c.data, c.rawLen)
	ends := unpackEnds(endsBuf, decBuf[c.dataLen:], int(c.lines))
	*decChunk = ci
	return decBuf[:c.dataLen], ends, decBuf
}

func (sb *Scrollback) lineBytes(index int) []byte {
	ci, li := sb.locate(index)
	c := &sb.chunks[ci]
	if !c.compressed {
		start, end := c.lineRange(li)
		return c.data[start:end]
	}
	var endsBuf [sbChunkLines]uint32
	raw := lz4Decompress(nil, c.data, c.rawLen)
	ends := unpackEnds(endsBuf[:], raw[c.dataLen:], int(c.lines))
	var start uint32
	if li > 0 {
		start = ends[li-1]
	}
	return raw[start:ends[li]]
}

func (sb *Scrollback) truncate(n int) {
	keep := max(n, 0)
	drop := sb.length - keep
	if drop <= 0 {
		return
	}
	sb.forgetNewestLinks(drop)
	if keep == 0 {
		sb.linkRows, sb.linkBytes = nil, 0
		clear(sb.chunks)
		sb.chunks = sb.chunks[:0]
		sb.headOff = 0
		sb.length = 0
		sb.gen++
		return
	}
	lastPos := sb.headOff + keep - 1
	lastCI := lastPos >> sbChunkShift
	lastCount := (lastPos & sbChunkMask) + 1
	if lastCI+1 < len(sb.chunks) {
		clear(sb.chunks[lastCI+1:])
		sb.chunks = sb.chunks[:lastCI+1]
	}
	c := &sb.chunks[lastCI]
	if c.compressed {
		c.decompressInPlace()
	} else {
		c.gramMask = nil
	}
	c.ends = c.ends[:lastCount]
	c.lines = uint16(lastCount)
	if len(c.wraps) > lastCount {
		clear(c.wraps[lastCount:])
		c.wraps = c.wraps[:lastCount]
	}
	c.data = c.data[:c.ends[lastCount-1]]
	sb.length = keep
	sb.gen++
}

func isBlankCell(c *uv.Cell) bool {
	return c.Content == " " && c.Width == 1 &&
		c.Style.Fg == nil && c.Style.Bg == nil && c.Style.UnderlineColor == nil &&
		c.Style.Underline == 0 && c.Style.Attrs == 0 &&
		c.Link.URL == "" && c.Link.Params == ""
}

func isPlainASCIICell(c *uv.Cell) bool {
	return c.Width == 1 && len(c.Content) == 1 && c.Content[0] < utf8.RuneSelf &&
		c.Style.Fg == nil && c.Style.Bg == nil && c.Style.UnderlineColor == nil &&
		c.Style.Attrs == 0 && c.Style.Underline == 0 &&
		c.Link.URL == "" && c.Link.Params == ""
}

func (sb *Scrollback) encodeLine(buf []byte, cells uv.Line, width int) []byte {
	buf = binary.AppendUvarint(buf, uint64(width))
	var style packedStyle
	var link uv.Link
	clear(sb.lineLinks)
	sb.lineLinks = sb.lineLinks[:0]
	for i := 0; i < len(cells); i++ {
		if style == (packedStyle{}) && link == (uv.Link{}) {
			for i < len(cells) && isPlainASCIICell(&cells[i]) {
				buf = append(buf, cells[i].Content[0])
				i++
			}
			if i == len(cells) {
				break
			}
		}
		c := &cells[i]
		if st := sb.packStyle(&c.Style); st != style {
			style = st
			buf = append(buf, sbStyle)
			buf = binary.AppendUvarint(buf, uint64(st.fg))
			buf = binary.AppendUvarint(buf, uint64(st.bg))
			buf = binary.AppendUvarint(buf, uint64(st.ul))
			buf = append(buf, st.attrs, st.underline)
		}
		if c.Link != link {
			link = c.Link
			buf = sb.appendLink(buf, link)
		}
		if c.Width != 1 {
			buf = append(buf, sbCell, uint8(max(0, min(c.Width, 255))))
		}
		buf = sb.appendContent(buf, c.Content)
	}
	return buf
}

//go:noinline
func growEncodeBuf(dst []byte, di, need int) []byte {
	out := slices.Grow(dst[:di], need)
	return out[:cap(out)]
}

const wide3Mask = uint64(sbCell) | 2<<8 | uint64(sbCell)<<40 | uint64(sbEmpty)<<56

func (sb *Scrollback) encodeCells(buf []byte, cells []cell, tab *cellTables, width int) []byte {
	buf = appendWidth(buf, width)
	var style packedStyle
	var link uv.Link
	var id uint16
	if len(sb.lineLinks) > 0 {
		clear(sb.lineLinks)
		sb.lineLinks = sb.lineLinks[:0]
	}
	n := len(cells)
	di := len(buf)
	dst := buf[:cap(buf)]
	if len(dst)-di < n*5+32 {
		dst = growEncodeBuf(dst, di, n*5+32)
	}
	for i := 0; i < n; i++ {
		c := cells[i]
		if c.style != id {
			id = c.style
			st := packedStyle{}
			var lnk uv.Link
			if id != 0 {
				s := tab.styles[id]
				st = s.packed
				if s.extra != 0 {
					st = sb.packStyle(&tab.extra[s.extra-1])
				}
				if s.link != 0 {
					lnk = tab.links[s.link-1]
				}
			}
			if st != style {
				style = st
				if st.fg < 0x80 && st.bg < 0x80 && st.ul < 0x80 {
					binary.LittleEndian.PutUint64(dst[di:], uint64(sbStyle)|uint64(st.fg)<<8|uint64(st.bg)<<16|uint64(st.ul)<<24|uint64(st.attrs)<<32|uint64(st.underline)<<40)
					di += 6
				} else {
					buf = appendPackedStyle(dst[:di], st)
					di = len(buf)
					dst = buf[:cap(buf)]
				}
			}
			if lnk != link {
				link = lnk
				buf = sb.appendLink(dst[:di], link)
				di = len(buf)
				dst = buf[:cap(buf)]
			}
			if len(dst)-di < (n-i)*5+16 {
				dst = growEncodeBuf(dst, di, (n-i)*5+32)
			}
		}
		if c.flags == 0 {
			r := c.r ^ runeBias
			if c.w == 0 && r < 0x10000 {
				if r < utf8.RuneSelf {
					dst[di] = byte(r)
					di++
				} else if r < 0x800 {
					dst[di], dst[di+1] = byte(0xc0|r>>6), byte(0x80|r&0x3f)
					di += 2
				} else {
					dst[di], dst[di+1], dst[di+2] = byte(0xe0|r>>12), byte(0x80|(r>>6)&0x3f), byte(0x80|r&0x3f)
					di += 3
				}
				continue
			}
			if id == 0 && c.w == 3 && i+1 < n && cells[i+1] == zeroWidthCell && r >= 0x800 && r < 0x10000 {
				b0 := uint64(0xe0 | r>>12)
				b1 := uint64(0x80 | (r>>6)&0x3f)
				b2 := uint64(0x80 | r&0x3f)
				binary.LittleEndian.PutUint64(dst[di:], wide3Mask|b0<<16|b1<<24|b2<<32)
				di += 8
				i++
				continue
			}
		}
		buf = dst[:di]
		if w := c.width(); w != 1 {
			buf = append(buf, sbCell, uint8(min(w, 255)))
		}
		switch {
		case c.flags&cellNoText != 0:
			buf = append(buf, sbEmpty)
		case c.flags&cellGrapheme != 0:
			buf = sb.appendContent(buf, tab.clusters[c.r])
		default:
			buf = utf8.AppendRune(buf, rune(c.r^runeBias))
		}
		di = len(buf)
		dst = buf[:cap(buf)]
		if len(dst)-di < (n-i)*5+16 {
			dst = growEncodeBuf(dst, di, (n-i)*5+32)
		}
	}
	return dst[:di]
}

func (sb *Scrollback) appendLink(buf []byte, l uv.Link) []byte {
	buf = append(buf, sbLink)
	if l == (uv.Link{}) || LinkURIDecodedLen(l.URL) > maxStoredLinkURL || len(l.Params) > maxStoredLinkParams {
		return append(buf, 0)
	}
	for k := range sb.lineLinks {
		if sb.lineLinks[k] == l {
			return binary.AppendUvarint(buf, uint64(2+k))
		}
	}
	sb.lineLinks = append(sb.lineLinks, l)
	sb.rowLinks += len(l.URL) + len(l.Params)
	buf = append(buf, 1)
	buf = appendString(buf, l.URL)
	return appendString(buf, l.Params)
}

func appendString(buf []byte, s string) []byte {
	buf = binary.AppendUvarint(buf, uint64(len(s)))
	return append(buf, s...)
}

func readString(data []byte, i int) ([]byte, int, bool) {
	if i >= len(data) {
		return nil, i, false
	}
	n, m := binary.Uvarint(data[i:])
	if m <= 0 || n > uint64(len(data)-i-m) {
		return nil, i, false
	}
	i += m
	return data[i : i+int(n)], i + int(n), true
}

func readLink(data []byte, i int, seen []uv.Link) (uv.Link, []uv.Link, int, bool) {
	k, m := binary.Uvarint(data[i:])
	if m <= 0 {
		return uv.Link{}, seen, i, false
	}
	i += m
	switch {
	case k == 0:
		return uv.Link{}, seen, i, true
	case k == 1:
		url, i, ok := readString(data, i)
		if !ok {
			return uv.Link{}, seen, i, false
		}
		params, i, ok := readString(data, i)
		if !ok {
			return uv.Link{}, seen, i, false
		}
		l := uv.Link{URL: string(url), Params: string(params)}
		return l, append(seen, l), i, true
	case k-2 < uint64(len(seen)):
		return seen[k-2], seen, i, true
	}
	return uv.Link{}, seen, i, false
}

func skipLink(data []byte, i int) (int, bool) {
	k, m := binary.Uvarint(data[i:])
	if m <= 0 {
		return i, false
	}
	i += m
	if k != 1 {
		return i, true
	}
	var ok bool
	if _, i, ok = readString(data, i); !ok {
		return i, false
	}
	_, i, ok = readString(data, i)
	return i, ok
}

func (sb *Scrollback) appendContent(buf []byte, s string) []byte {
	if len(s) == 1 && s[0] < utf8.RuneSelf {
		return append(buf, s[0])
	}
	if s == "" {
		return append(buf, sbEmpty)
	}
	r, size := utf8.DecodeRuneInString(s)
	if size == len(s) && !(r == utf8.RuneError && size == 1) {
		return append(buf, s...)
	}
	buf = append(buf, sbGrapheme)
	return appendString(buf, s)
}

func (sb *Scrollback) packStyle(s *uv.Style) packedStyle {
	st := packedStyle{attrs: s.Attrs, underline: uint8(s.Underline)}
	if s.Fg != nil {
		st.fg = sb.packColor(s.Fg)
	}
	if s.Bg != nil {
		st.bg = sb.packColor(s.Bg)
	}
	if s.UnderlineColor != nil {
		st.ul = sb.packColor(s.UnderlineColor)
	}
	return st
}

func (sb *Scrollback) unpackStyle(st packedStyle) uv.Style {
	return uv.Style{
		Fg:             sb.unpackColor(st.fg),
		Bg:             sb.unpackColor(st.bg),
		UnderlineColor: sb.unpackColor(st.ul),
		Underline:      uv.Underline(st.underline),
		Attrs:          st.attrs,
	}
}

func (sb *Scrollback) packColor(c color.Color) uint32 {
	switch v := c.(type) {
	case nil:
		return colorNil
	case ansi.BasicColor:
		return colorBasic | uint32(v)<<colorTagBits
	case ansi.IndexedColor:
		return colorIndexed | uint32(v)<<colorTagBits
	case ansi.RGBColor:
		return colorTrue | (uint32(v.R)<<16|uint32(v.G)<<8|uint32(v.B))<<colorTagBits
	case color.RGBA:
		if v.A == 0xff {
			return colorRGB | (uint32(v.R)<<16|uint32(v.G)<<8|uint32(v.B))<<colorTagBits
		}
	}
	return sb.internColor(c)
}

func (sb *Scrollback) internColor(c color.Color) uint32 {
	comparable := reflect.TypeOf(c).Comparable()
	if comparable {
		if sb.colorIdx == nil {
			sb.colorIdx = make(map[color.Color]uint32)
		}
		if i, ok := sb.colorIdx[c]; ok {
			return colorInterned | i<<colorTagBits
		}
	}
	if len(sb.colors) >= internCap || !comparable {
		r, g, b, _ := c.RGBA()
		return colorRGB | ((r>>8)<<16|(g>>8)<<8|b>>8)<<colorTagBits
	}
	sb.colors = append(sb.colors, c)
	i := uint32(len(sb.colors) - 1)
	sb.colorIdx[c] = i
	return colorInterned | i<<colorTagBits
}

func (sb *Scrollback) unpackColor(v uint32) color.Color {
	if v&colorTagMask == colorInterned {
		if payload := v >> colorTagBits; payload < uint32(len(sb.colors)) {
			return sb.colors[payload]
		}
		return nil
	}
	return unpackFixedColorValue(v)
}

func (sb *Scrollback) markNewest(f rowFlag) {
	if sb.length == 0 {
		return
	}
	ci, li := sb.locate(sb.length - 1)
	sb.chunks[ci].setFlag(li, f)
}

func (sb *Scrollback) setWrapped(index int, wrapped bool) {
	if index < 0 || index >= sb.length {
		return
	}
	ci, li := sb.locate(index)
	sb.chunks[ci].setFlag(li, wrapFlag(wrapped))
}

func (sb *Scrollback) setPadded(index int) {
	if index < 0 || index >= sb.length {
		return
	}
	ci, li := sb.locate(index)
	c := &sb.chunks[ci]
	c.setFlag(li, c.flagAt(li)|rowPadded)
}

// LineWrapped reports whether the line at index, oldest first, carried on to
// the next line by autowrap. The last line of the ring carries on to the
// screen's first row.
func (sb *Scrollback) LineWrapped(index int) bool {
	if index < 0 || index >= sb.length {
		return false
	}
	ci, li := sb.locate(index)
	return sb.chunks[ci].flagAt(li)&rowWrapped != 0
}

func (sb *Scrollback) lineFlags(index int) rowFlag {
	if index < 0 || index >= sb.length {
		return 0
	}
	ci, li := sb.locate(index)
	return sb.chunks[ci].flagAt(li)
}

// Len returns the number of lines in the ring.
func (sb *Scrollback) Len() int {
	return sb.length
}

// Line returns the line at index, oldest first, decoded to its original
// width, or nil when index is out of range. The result is shared with later
// calls for the same index until the ring changes, so callers must not write
// to it.
func (sb *Scrollback) Line(index int) uv.Line {
	if index < 0 || index >= sb.length {
		return nil
	}
	sb.cacheMu.Lock()
	defer sb.cacheMu.Unlock()
	if sb.cacheGen != sb.gen {
		sb.clearCacheLocked()
	}
	if line, ok := sb.cache[index]; ok {
		return line
	}
	ci, li := sb.locate(index)
	c := &sb.chunks[ci]
	var raw []byte
	var ends []uint32
	if !c.compressed {
		raw = c.data
		ends = c.ends
	} else if sb.decompChunk == ci && sb.decompGen == sb.gen {
		raw = sb.decompBuf[:c.dataLen]
		ends = sb.decompEnds[:c.lines]
	} else {
		sb.decompBuf = lz4Decompress(sb.decompBuf, c.data, c.rawLen)
		if sb.decompEnds == nil {
			sb.decompEnds = new([sbChunkLines]uint32)
		}
		ends = unpackEnds(sb.decompEnds[:], sb.decompBuf[c.dataLen:], int(c.lines))
		sb.decompChunk = ci
		sb.decompGen = sb.gen
		raw = sb.decompBuf[:c.dataLen]
	}
	if sb.decodeCtx == nil {
		sb.decodeCtx = new(sbDecodeCtx)
	}
	var start uint32
	if li > 0 {
		start = ends[li-1]
	}
	line := sb.decodeLineCtx(raw[start:ends[li]], sb.decodeCtx)
	if len(sb.cache) >= cacheCap || sb.cacheCells+len(line) > cacheCellCap {
		clear(sb.cache)
		sb.cacheCells = 0
	}
	if sb.cache == nil {
		sb.cache = make(map[int]uv.Line)
	}
	sb.cache[index] = line
	sb.cacheCells += len(line)
	return line
}

//go:noinline
func (sb *Scrollback) clearCacheLocked() {
	clear(sb.cache)
	sb.cacheCells = 0
	sb.cacheGen = sb.gen
	sb.decompChunk = -1
}

func (sb *Scrollback) releaseCache() {
	sb.spareEnds = nil
	for i := range sb.chunks {
		if !sb.chunks[i].compressed && len(sb.chunks[i].data) >= 1024 {
			sb.chunks[i].compress(nil)
		}
	}
	sb.cacheMu.Lock()
	sb.cache = nil
	sb.cacheCells = 0
	sb.decompBuf = nil
	sb.decompEnds = nil
	sb.decompChunk = -1
	sb.cacheMu.Unlock()
}

func (sb *Scrollback) decodeLine(data []byte) uv.Line {
	var ctx sbDecodeCtx
	return sb.decodeLineCtx(data, &ctx)
}

func (sb *Scrollback) decodeLineCtx(data []byte, ctx *sbDecodeCtx) uv.Line {
	width, n := binary.Uvarint(data)
	if n <= 0 {
		return nil
	}
	return sb.decodeFreshInto(make(uv.Line, width), data[n:], ctx)
}

func lineWidth(data []byte) (width, n int) {
	w, n := binary.Uvarint(data)
	if n <= 0 {
		return 0, n
	}
	return int(w), n
}

type decodeStyleCache struct {
	st   packedStyle
	link uv.Link
	id   uint16
	used bool
}

func (sb *Scrollback) decodeCellRows(from, end int, tab *cellTables, block []cell, out [][]cell, plain []bool, decBuf []byte, decChunk *int) ([][]cell, []bool, []cell, []byte, bool) {
	from, end = max(from, 0), min(end, sb.length)
	if from >= end {
		return out[:0], plain[:0], block, decBuf, true
	}
	var endsBuf [sbChunkLines]uint32
	*decChunk = -1
	total := 0
	for i := from; i < end; i++ {
		ci, li := sb.locate(i)
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], decChunk)
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		w, _ := lineWidth(raw[start:ends[li]])
		total += w
	}
	if cap(block) < total {
		block = make([]cell, total)
	} else {
		block = block[:total]
	}
	out = slices.Grow(out[:0], end-from)
	plain = slices.Grow(plain[:0], end-from)
	var sc [8]decodeStyleCache
	at := 0
	for i := from; i < end; i++ {
		ci, li := sb.locate(i)
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], decChunk)
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		data := raw[start:ends[li]]
		w, n := lineWidth(data)
		row := block[at : at+w : at+w]
		at += w
		noWide := true
		if n > 0 {
			var ok bool
			noWide, ok = sb.decodeCellsInto(row, data[n:], tab, &sc)
			if !ok {
				return out[:0], plain[:0], block, decBuf, false
			}
		} else {
			clear(row)
		}
		out = append(out, row)
		plain = append(plain, noWide)
	}
	return out, plain, block, decBuf, true
}

func (sb *Scrollback) decodeCellsInto(dst []cell, data []byte, tab *cellTables, cache *[8]decodeStyleCache) (bool, bool) {
	x := 0
	noWide := true
	var style packedStyle
	var link uv.Link
	var linksBuf [4]uv.Link
	links := linksBuf[:0]
	styleID := uint16(0)
	lookupStyle := func() (uint16, bool) {
		if style == (packedStyle{}) && link == (uv.Link{}) {
			return 0, true
		}
		slot := (style.fg ^ style.bg*3 ^ style.ul*7 ^ uint32(style.attrs)*13 ^ uint32(style.underline)*29) & 7
		if e := &cache[slot]; e.used && e.st == style && e.link == link {
			return e.id, true
		}
		uvs := sb.unpackStyle(style)
		id, ok := tab.styleID(&uvs, &link)
		if !ok {
			return 0, false
		}
		cache[slot] = decodeStyleCache{st: style, link: link, id: id, used: true}
		return id, true
	}
loop:
	for i := 0; i < len(data) && x < len(dst); {
		b := data[i]
		if b < utf8.RuneSelf {
			rem := min(len(data)-i, len(dst)-x)
			j := 0
			for j < rem && data[i+j] < utf8.RuneSelf {
				dst[x+j] = cell{r: uint32(data[i+j]) ^ runeBias, style: styleID}
				j++
			}
			i += j
			x += j
			continue
		}
		switch b {
		case sbStyle:
			var ok bool
			style, i, ok = readStyle(data, i+1)
			if !ok {
				break loop
			}
			if styleID, ok = lookupStyle(); !ok {
				return false, false
			}
		case sbLink:
			var ok bool
			link, links, i, ok = readLink(data, i+1, links)
			if !ok {
				break loop
			}
			if styleID, ok = lookupStyle(); !ok {
				return false, false
			}
		case sbCell:
			if i+1 >= len(data) {
				break loop
			}
			w := data[i+1]
			c, next, ok, overflow := sb.readCellContent(data, i+2, tab)
			if overflow {
				return false, false
			}
			if !ok {
				break loop
			}
			i = next
			c.w = w ^ 1
			if c.w != 0 {
				noWide = false
			}
			c.style = styleID
			dst[x] = c
			x++
		case sbSpaces:
			if i+1 >= len(data) {
				break loop
			}
			end := min(x+int(data[i+1]), len(dst))
			clear(dst[x:end])
			x = end
			i += 2
		default:
			c, next, ok, overflow := sb.readCellContent(data, i, tab)
			if overflow {
				return false, false
			}
			if !ok {
				break loop
			}
			i = next
			c.style = styleID
			dst[x] = c
			x++
		}
	}
	clear(dst[x:])
	return noWide, true
}

func (sb *Scrollback) readCellContent(data []byte, i int, tab *cellTables) (cell, int, bool, bool) {
	if i >= len(data) {
		return cell{}, i, false, false
	}
	switch data[i] {
	case sbEmpty:
		return cell{flags: cellNoText}, i + 1, true, false
	case sbGrapheme:
		s, next, ok := readString(data, i+1)
		if !ok {
			return cell{}, i, false, false
		}
		id, ok := tab.clusterID(string(s))
		if !ok {
			return cell{}, i, false, true
		}
		return cell{r: id, flags: cellGrapheme}, next, true, false
	case sbStyle, sbLink, sbCell, sbSpaces:
		return cell{}, i, false, false
	}
	if b := data[i]; b < utf8.RuneSelf {
		return cell{r: uint32(b) ^ runeBias}, i + 1, true, false
	}
	r, size := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && size <= 1 {
		return cell{}, i, false, false
	}
	return cell{r: uint32(r) ^ runeBias}, i + size, true, false
}

func (sb *Scrollback) unpackStyleCtx(st packedStyle, ctx *sbDecodeCtx) uv.Style {
	if st == (packedStyle{}) {
		return uv.Style{}
	}
	slot := (st.fg ^ st.bg*3 ^ st.ul*7 ^ uint32(st.attrs)*13 ^ uint32(st.underline)*29) & 15
	if e := &ctx.styles[slot]; e.used && e.st == st {
		return e.uvs
	}
	uvs := sb.unpackStyle(st)
	ctx.styles[slot] = sbStyleCacheEntry{st: st, uvs: uvs, used: true}
	return uvs
}

func (sb *Scrollback) readContentCtx(data []byte, i int, ctx *sbDecodeCtx) (string, int, bool) {
	if i >= len(data) {
		return "", i, false
	}
	switch data[i] {
	case sbEmpty:
		return "", i + 1, true
	case sbGrapheme:
		s, next, ok := readString(data, i+1)
		if !ok {
			return "", i, false
		}
		if len(s) > 0 && len(s) <= 32 {
			h := clusterHash(s) & 15
			slot := &ctx.graphemes[h]
			if slot.used && slot.s == string(s) {
				return slot.s, next, true
			}
			str := string(s)
			*slot = sbGraphemeCacheEntry{s: str, used: true}
			return str, next, true
		}
		return string(s), next, true
	case sbStyle, sbLink, sbCell, sbSpaces:
		return "", i, false
	}
	if b := data[i]; b < utf8.RuneSelf {
		return asciiStr[b], i + 1, true
	}
	r, size := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && size <= 1 {
		return "", i, false
	}
	if r >= symbolFirst && r < symbolEnd {
		off := int(r-symbolFirst) * 3
		return symbolStr[off : off+3], i + size, true
	}
	slot := &ctx.runes[(uint32(r)*2654435761)>>26]
	if slot.r == r {
		return slot.s, i + size, true
	}
	s := string(data[i : i+size])
	*slot = sbRuneCacheEntry{r: r, s: s}
	return s, i + size, true
}

func (sb *Scrollback) decodeFreshInto(line uv.Line, data []byte, ctx *sbDecodeCtx) uv.Line {
	x := 0
	var style uv.Style
	var link uv.Link
	var linksBuf [4]uv.Link
	links := linksBuf[:0]
	plain := true
	i := 0
	for i < len(data) && x < len(line) {
		if b := data[i]; b < utf8.RuneSelf {
			rem := min(len(data)-i, len(line)-x)
			j := 0
			if plain {
				for j < rem && data[i+j] < utf8.RuneSelf {
					d := &line[x+j]
					d.Content = asciiStr[data[i+j]]
					d.Width = 1
					j++
				}
			} else {
				for j < rem && data[i+j] < utf8.RuneSelf {
					line[x+j] = uv.Cell{Content: asciiStr[data[i+j]], Style: style, Link: link, Width: 1}
					j++
				}
			}
			i += j
			x += j
			continue
		}
		switch data[i] {
		case sbStyle:
			var st packedStyle
			if i+5 < len(data) && data[i+1]|data[i+2]|data[i+3]|data[i+4]|data[i+5] == 0 {
				i += 6
				style = uv.Style{}
			} else {
				var ok bool
				st, i, ok = readStyle(data, i+1)
				if !ok {
					i = len(data)
					break
				}
				style = sb.unpackStyleCtx(st, ctx)
			}
			plain = style == (uv.Style{}) && link == (uv.Link{})
		case sbLink:
			var ok bool
			link, links, i, ok = readLinkCached(data, i+1, links, &ctx.links)
			if !ok {
				i = len(data)
				break
			}
			plain = style == (uv.Style{}) && link == (uv.Link{})
		case sbCell:
			if i+1 >= len(data) {
				i = len(data)
				break
			}
			w := int(data[i+1])
			content, next, ok := sb.readContentCtx(data, i+2, ctx)
			if !ok {
				i = len(data)
				break
			}
			i = next
			if plain {
				d := &line[x]
				d.Content = content
				d.Width = w
			} else {
				line[x] = uv.Cell{Content: content, Style: style, Link: link, Width: w}
			}
			x++
		case sbSpaces:
			if i+1 >= len(data) {
				i = len(data)
				break
			}
			end := min(x+int(data[i+1]), len(line))
			fillBlankUV(line[x:end])
			x = end
			i += 2
		default:
			content, next, ok := sb.readContentCtx(data, i, ctx)
			if !ok {
				i = len(data)
				break
			}
			i = next
			if plain {
				d := &line[x]
				d.Content = content
				d.Width = 1
			} else {
				line[x] = uv.Cell{Content: content, Style: style, Link: link, Width: 1}
			}
			x++
		}
	}
	for ; x < len(line); x++ {
		d := &line[x]
		d.Content = " "
		d.Width = 1
	}
	return line
}

func (sb *Scrollback) decodeReuseInto(line uv.Line, data []byte, ctx *sbDecodeCtx, prevStyled int) (used, maxStyled int) {
	x := 0
	var style uv.Style
	var link uv.Link
	var linksBuf [4]uv.Link
	links := linksBuf[:0]
	plain := true
	i := 0
	for i < len(data) && x < len(line) {
		if b := data[i]; b < utf8.RuneSelf {
			rem := min(len(data)-i, len(line)-x)
			j := 0
			if plain {
				for j < rem && data[i+j] < utf8.RuneSelf {
					if x+j < prevStyled {
						line[x+j] = uv.Cell{Content: asciiStr[data[i+j]], Width: 1}
					} else {
						d := &line[x+j]
						d.Content = asciiStr[data[i+j]]
						d.Width = 1
					}
					j++
				}
			} else {
				for j < rem && data[i+j] < utf8.RuneSelf {
					line[x+j] = uv.Cell{Content: asciiStr[data[i+j]], Style: style, Link: link, Width: 1}
					j++
				}
				if x+j > maxStyled {
					maxStyled = x + j
				}
			}
			i += j
			x += j
			continue
		}
		switch data[i] {
		case sbStyle:
			var st packedStyle
			if i+5 < len(data) && data[i+1]|data[i+2]|data[i+3]|data[i+4]|data[i+5] == 0 {
				i += 6
				style = uv.Style{}
			} else {
				var ok bool
				st, i, ok = readStyle(data, i+1)
				if !ok {
					i = len(data)
					break
				}
				style = sb.unpackStyleCtx(st, ctx)
			}
			plain = style == (uv.Style{}) && link == (uv.Link{})
		case sbLink:
			var ok bool
			link, links, i, ok = readLinkCached(data, i+1, links, &ctx.links)
			if !ok {
				i = len(data)
				break
			}
			plain = style == (uv.Style{}) && link == (uv.Link{})
		case sbCell:
			if i+1 >= len(data) {
				i = len(data)
				break
			}
			w := int(data[i+1])
			content, next, ok := sb.readContentCtx(data, i+2, ctx)
			if !ok {
				i = len(data)
				break
			}
			i = next
			if plain && x >= prevStyled {
				d := &line[x]
				d.Content = content
				d.Width = w
			} else {
				line[x] = uv.Cell{Content: content, Style: style, Link: link, Width: w}
				if !plain && x+1 > maxStyled {
					maxStyled = x + 1
				}
			}
			x++
		case sbSpaces:
			if i+1 >= len(data) {
				i = len(data)
				break
			}
			end := min(x+int(data[i+1]), len(line))
			fillBlankUV(line[x:end])
			x = end
			i += 2
		default:
			content, next, ok := sb.readContentCtx(data, i, ctx)
			if !ok {
				i = len(data)
				break
			}
			i = next
			if plain && x >= prevStyled {
				d := &line[x]
				d.Content = content
				d.Width = 1
			} else {
				line[x] = uv.Cell{Content: content, Style: style, Link: link, Width: 1}
				if !plain && x+1 > maxStyled {
					maxStyled = x + 1
				}
			}
			x++
		}
	}
	return x, maxStyled
}

func (sb *Scrollback) decodeInto(line uv.Line, data []byte) uv.Line {
	var ctx sbDecodeCtx
	used, _ := sb.decodeReuseInto(line, data, &ctx, len(line))
	fillBlankUV(line[used:])
	return line
}

func readStyle(data []byte, i int) (packedStyle, int, bool) {
	var st packedStyle
	var vals [3]uint32
	for k := range vals {
		v, m := binary.Uvarint(data[i:])
		if m <= 0 {
			return st, i, false
		}
		vals[k] = uint32(v)
		i += m
	}
	if i+2 > len(data) {
		return st, i, false
	}
	st = packedStyle{fg: vals[0], bg: vals[1], ul: vals[2], attrs: data[i], underline: data[i+1]}
	return st, i + 2, true
}

func (sb *Scrollback) readContent(data []byte, i int) (string, int, bool) {
	if i >= len(data) {
		return "", i, false
	}
	switch data[i] {
	case sbEmpty:
		return "", i + 1, true
	case sbGrapheme:
		s, next, ok := readString(data, i+1)
		if !ok {
			return "", i, false
		}
		return string(s), next, true
	case sbStyle, sbLink, sbCell, sbSpaces:
		return "", i, false
	}
	if b := data[i]; b < utf8.RuneSelf {
		return asciiStr[b], i + 1, true
	}
	r, size := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && size <= 1 {
		return "", i, false
	}
	return string(data[i : i+size]), i + size, true
}

func skipContent(data []byte, i int) (int, bool) {
	if i >= len(data) {
		return i, false
	}
	switch data[i] {
	case sbEmpty:
		return i + 1, true
	case sbGrapheme:
		_, next, ok := readString(data, i+1)
		if !ok {
			return i, false
		}
		return next, true
	case sbStyle, sbLink, sbCell, sbSpaces:
		return i, false
	}
	if data[i] < utf8.RuneSelf {
		return i + 1, true
	}
	r, size := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && size <= 1 {
		return i, false
	}
	return i + size, true
}

// Lines returns every line in the ring, oldest first, each decoded fresh.
func (sb *Scrollback) Lines() []uv.Line {
	length := sb.length
	if length == 0 {
		return nil
	}
	result := make([]uv.Line, length)
	var ctx sbDecodeCtx
	sp := sbDataPool.Get().(*[]byte)
	decBuf := *sp
	*sp = nil
	sbDataPool.Put(sp)
	defer func() {
		if cap(decBuf) >= 4096 && cap(decBuf) <= 1<<20 {
			p := sbDataPool.Get().(*[]byte)
			*p = decBuf[:0]
			sbDataPool.Put(p)
		}
	}()
	var endsBuf [sbChunkLines]uint32
	decChunk := -1
	for i := range length {
		ci, li := sb.locate(i)
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		result[i] = sb.decodeLineCtx(raw[start:ends[li]], &ctx)
	}
	return result
}

// Clear drops every line and the storage behind it.
func (sb *Scrollback) Clear() {
	count := sb.length
	sb.chunks = nil
	sb.headOff = 0
	sb.length = 0
	sb.linkRows, sb.linkBytes = nil, 0
	sb.spareEnds = nil
	sb.base += int64(count)
	sb.gen++
	sb.cacheMu.Lock()
	sb.clearCacheLocked()
	sb.decompBuf = nil
	sb.decompEnds = nil
	sb.decodeCtx = nil
	sb.cacheMu.Unlock()
	if sb.onTrim != nil && count > 0 {
		sb.onTrim(count)
	}
}

// ClipHistoryRow is a scrollback line as it may be drawn in width columns.
//
// History keeps the width it was written at, deliberately: a resize reflows
// only the screen and the history lines it takes back (reflow.go), so that a
// resize costs what the screen holds and not what the history holds. A pane
// that narrowed since can then hold a double-width rune whose
// lead is in its last column. Drawn whole, that rune makes the row one column
// wider than the pane, and the compositor puts the extra column over the pane
// next door.
//
// The fix belongs where the row is drawn and not in the history. Blanking the
// rune in the stored line, which a resize once did, lost it for good: a pane
// that narrowed and widened again showed a space where the character was, and
// so did every capture of it. So the stored line keeps the rune, and a reader
// that puts a history row into a grid of the pane's width passes it through
// here first. The screenshot grid is one, and the client's pane renderer is
// another. The renderer needs it too: the frame does cut an overlong row at
// the pane's border, but that cut drops the whole wide cell, so the last
// column lost its background, the copy cursor and any selection. The cut cell becomes a blank that keeps its style, so a run of
// coloured background does not gain a notch.
//
// The line is returned as it is when nothing straddles the edge. Otherwise it
// is a copy, because the line can be the scrollback cache's own slice.
func ClipHistoryRow(line uv.Line, width int) uv.Line {
	if width <= 0 || width > len(line) {
		return line
	}
	edge := line[width-1]
	if edge.Width <= 1 {
		return line
	}
	out := make(uv.Line, width)
	copy(out, line[:width])
	out[width-1] = uv.Cell{Content: " ", Width: 1, Style: edge.Style}
	return out
}

// Base is the number of the oldest line. Line index is number Base()+index.
// A drop from the old end, by trim, clear or a smaller limit, moves it, so a
// line keeps its number until it is dropped. A resize renumbers the history
// back from the main screen's cursor row (Emulator.Resize).
func (sb *Scrollback) Base() int64 {
	return sb.base
}

// SetBase sets the number of the oldest line, to carry over the numbering
// of another ring.
func (sb *Scrollback) SetBase(base int64) {
	if base == sb.base {
		return
	}
	sb.base = base
	sb.epoch++
	sb.gen++
}

// Epoch changes when the screen clears its history or a resize or SetBase
// moves the numbers. Trimming the oldest rows does not change it. A reader
// that keeps lines by number drops them when the epoch changes.
func (sb *Scrollback) Epoch() uint64 {
	return sb.epoch
}

// MaxLines returns the ring's capacity.
func (sb *Scrollback) MaxLines() int {
	return sb.maxLines
}

// SetMaxLines resizes the ring, keeping the newest lines that fit.
func (sb *Scrollback) SetMaxLines(maxLines int) {
	if maxLines <= 0 {
		maxLines = DefaultScrollbackSize
	}
	if maxLines == sb.maxLines {
		return
	}
	sb.maxLines = maxLines
	sb.gen++
	if sb.length > maxLines {
		sb.dropOldest(sb.length - maxLines)
	}
}

type snapLinkCacheEntry struct {
	link uv.Link
	used bool
}

func readLinkCached(data []byte, i int, seen []uv.Link, cache *[8]snapLinkCacheEntry) (uv.Link, []uv.Link, int, bool) {
	k, m := binary.Uvarint(data[i:])
	if m <= 0 {
		return uv.Link{}, seen, i, false
	}
	i += m
	switch {
	case k == 0:
		return uv.Link{}, seen, i, true
	case k == 1:
		url, next, ok := readString(data, i)
		if !ok {
			return uv.Link{}, seen, i, false
		}
		params, next, ok := readString(data, next)
		if !ok {
			return uv.Link{}, seen, i, false
		}
		h := uint32(len(url)*31 + len(params)*17)
		if len(url) > 0 {
			h ^= uint32(url[len(url)-1]) * 13
		}
		slot := &cache[h&7]
		var l uv.Link
		if slot.used && slot.link.URL == string(url) && slot.link.Params == string(params) {
			l = slot.link
		} else {
			l = uv.Link{URL: string(url), Params: string(params)}
			*slot = snapLinkCacheEntry{link: l, used: true}
		}
		return l, append(seen, l), next, true
	case k-2 < uint64(len(seen)):
		return seen[k-2], seen, i, true
	}
	return uv.Link{}, seen, i, false
}
