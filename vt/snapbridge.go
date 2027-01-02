//go:build !js

package vt

import (
	"encoding/binary"
	"fmt"
	"image/color"
	"slices"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt/internal/snapbridge"
)

func init() {
	snapbridge.PackScreen = packScreenDirect
	snapbridge.PackScrollback = packScrollbackDirect
	snapbridge.ApplyScrollback = applyScrollbackDirect
	snapbridge.ApplyScreen = applyScreenDirect
}

func finishPackedBlob(buf []byte, rows int) []byte {
	var count [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(count[:], uint64(rows))
	start := binary.MaxVarintLen64 - n
	copy(buf[start:], count[:n])
	return buf[start:]
}

func appendPackedCellContent(buf []byte, w int, content []byte) []byte {
	if w == 1 && len(content) == 1 {
		return append(buf, 5, content[0])
	}
	if w < 0 {
		w = 0
	}
	code := uint64(w)
	if w > 2 {
		code = 3
	}
	buf = binary.AppendUvarint(buf, uint64(len(content))<<2|code)
	if code == 3 {
		buf = binary.AppendUvarint(buf, uint64(w))
	}
	return append(buf, content...)
}

func packScreenDirect(term any, width, height int, main bool, styleIndex func(uv.Style, uv.Link) uint32) ([]byte, bool) {
	e, ok := term.(*Emulator)
	if !ok || e == nil {
		return nil, false
	}
	g := e.scr.buf
	if main {
		g = e.scrs[0].buf
	}
	if width != g.width || height != len(g.rows) {
		return nil, false
	}

	var mapStack [256]uint32
	var styleMap []uint32
	if len(g.tab.styles) <= len(mapStack) {
		styleMap = mapStack[:len(g.tab.styles)]
	} else {
		styleMap = make([]uint32, len(g.tab.styles))
	}
	mapStyle := func(id uint16) uint32 {
		if id == 0 {
			return 0
		}
		if v := styleMap[id]; v != 0 {
			return v - 1
		}
		st, l := g.tab.decodeStyle(id)
		idx := styleIndex(st, l)
		styleMap[id] = idx + 1
		return idx
	}
	isBlank := func(c cell) bool {
		if c.w != 0 {
			return false
		}
		if c.style != 0 && !g.tab.styleZero(c.style) {
			return false
		}
		if c.flags == 0 {
			return c.r == 0
		}
		if c.flags&cellGrapheme != 0 {
			return g.tab.clusters[c.r] == " "
		}
		return false
	}

	buf := make([]byte, binary.MaxVarintLen64, binary.MaxVarintLen64+height*64)
	var rbuf [4]byte
	for y := range height {
		r := &g.rows[y]
		buf = binary.AppendUvarint(buf, uint64(width))
		if !r.live {
			buf = append(buf, 0)
			continue
		}
		cells := r.cells
		kept := min(g.ext[y], width)
		for kept > 0 && isBlank(cells[kept-1]) {
			kept--
		}
		buf = binary.AppendUvarint(buf, uint64(kept))
		for i := 0; i < kept; {
			sidx := mapStyle(cells[i].style)
			j := i + 1
			for j < kept && (cells[j].style == cells[i].style || mapStyle(cells[j].style) == sidx) {
				j++
			}
			buf = binary.AppendUvarint(buf, uint64(sidx))
			buf = binary.AppendUvarint(buf, uint64(j-i))
			buf = slices.Grow(buf, (j-i)*2)
			for _, c := range cells[i:j] {
				if c.w == 0 && c.flags == 0 {
					rv := c.r ^ runeBias
					if rv < utf8.RuneSelf {
						buf = append(buf, 5, byte(rv))
						continue
					}
					rn := utf8.EncodeRune(rbuf[:], rune(rv))
					buf = appendPackedCellContent(buf, 1, rbuf[:rn])
					continue
				}
				w := c.width()
				switch {
				case c.flags&cellNoText != 0:
					buf = appendPackedCellContent(buf, w, nil)
				case c.flags&cellGrapheme != 0:
					s := g.tab.clusters[c.r]
					code := uint64(w)
					if w > 2 {
						code = 3
					}
					buf = binary.AppendUvarint(buf, uint64(len(s))<<2|code)
					if code == 3 {
						buf = binary.AppendUvarint(buf, uint64(w))
					}
					buf = append(buf, s...)
				default:
					rn := utf8.EncodeRune(rbuf[:], rune(c.r^runeBias))
					buf = appendPackedCellContent(buf, w, rbuf[:rn])
				}
			}
			i = j
		}
	}
	return finishPackedBlob(buf, height), true
}

type snapStyleCache struct {
	st   packedStyle
	link uv.Link
	idx  uint32
	used bool
}

type snapCellTok struct {
	off   uint32
	n     uint16
	width uint8
	style uint32
}

func packScrollbackDirect(cp any, styleIndex func(uv.Style, uv.Link) uint32) (blob, wraps, pads []byte, ok bool) {
	sc, ok := cp.(*ScrollbackCopy)
	if !ok || sc == nil {
		return nil, nil, nil, false
	}
	sb := sc.lines()
	if sb == nil || sb.length == 0 {
		buf := make([]byte, binary.MaxVarintLen64, binary.MaxVarintLen64+1)
		return finishPackedBlob(buf, 0), nil, nil, true
	}

	nLines := sb.length
	buf := make([]byte, binary.MaxVarintLen64, binary.MaxVarintLen64+nLines*48)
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
	decChunk := -1

	var cache [32]snapStyleCache
	var linkCache [8]snapLinkCacheEntry
	lookupStyle := func(st packedStyle, link uv.Link) uint32 {
		if st == (packedStyle{}) && link == (uv.Link{}) {
			return 0
		}
		slot := (st.fg ^ st.bg*3 ^ st.ul*7 ^ uint32(st.attrs)*13 ^ uint32(st.underline)*29) & 31
		if e := &cache[slot]; e.used && e.st == st && e.link == link {
			return e.idx
		}
		idx := styleIndex(sb.unpackStyle(st), link)
		cache[slot] = snapStyleCache{st: st, link: link, idx: idx, used: true}
		return idx
	}

	var toks []snapCellTok
	var linksBuf [4]uv.Link
	var endsBuf [sbChunkLines]uint32
	rows := 0
	for i := 0; i < nLines; {
		ci, li := sb.locate(i)
		c := &sb.chunks[ci]
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		limit := min(c.lineCount(), li+(nLines-i))
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		for ; li < limit; li++ {
			stop := ends[li]
			data := raw[start:stop]
			start = stop
			f := c.flagAt(li)
			if f&rowWrapped != 0 {
				if wraps == nil {
					wraps = make([]byte, (nLines+7)/8)
				}
				wraps[i/8] |= 1 << (i % 8)
			}
			if f&rowPadded != 0 {
				if pads == nil {
					pads = make([]byte, (nLines+7)/8)
				}
				pads[i/8] |= 1 << (i % 8)
			}
			w, n := lineWidth(data)
			if n <= 0 {
				i++
				continue
			}
			rows++
			rem := data[n:]
			k := lowASCII7Len(rem)
			if k == len(rem) {
				kept := min(k, w)
				for kept > 0 && rem[kept-1] == ' ' {
					kept--
				}
				buf = binary.AppendUvarint(buf, uint64(w))
				buf = binary.AppendUvarint(buf, uint64(kept))
				if kept > 0 {
					buf = append(buf, 0)
					buf = binary.AppendUvarint(buf, uint64(kept))
					pos := len(buf)
					buf = slices.Grow(buf, kept*2)[:pos+kept*2]
					for j := range kept {
						buf[pos+j*2] = 5
						buf[pos+j*2+1] = rem[j]
					}
				}
				i++
				continue
			}

			if cap(toks) < w {
				toks = make([]snapCellTok, w)
			}
			toks = toks[:0]
			var style packedStyle
			var link uv.Link
			links := linksBuf[:0]
			sidx := uint32(0)
			styleDirty := false
			p := 0
			if k > 0 {
				m := min(k, w)
				for j := range m {
					toks = append(toks, snapCellTok{off: uint32(j), n: 1, width: 1, style: 0})
				}
				p = m
			}
			for p < len(rem) && len(toks) < w {
				b := rem[p]
				if b < utf8.RuneSelf {
					if styleDirty {
						sidx = lookupStyle(style, link)
						styleDirty = false
					}
					maxN := min(len(rem)-p, w-len(toks))
					j := 0
					for j < maxN && rem[p+j] < utf8.RuneSelf {
						toks = append(toks, snapCellTok{off: uint32(p + j), n: 1, width: 1, style: sidx})
						j++
					}
					p += j
					continue
				}
				switch b {
				case sbStyle:
					if p+5 < len(rem) && rem[p+1]|rem[p+2]|rem[p+3]|rem[p+4]|rem[p+5] == 0 {
						style = packedStyle{}
						p += 6
					} else {
						var ok bool
						style, p, ok = readStyle(rem, p+1)
						if !ok {
							p = len(rem)
							break
						}
					}
					styleDirty = true
				case sbLink:
					var ok bool
					link, links, p, ok = readLinkCached(rem, p+1, links, &linkCache)
					if !ok {
						p = len(rem)
						break
					}
					styleDirty = true
				case sbCell:
					if p+1 >= len(rem) {
						p = len(rem)
						break
					}
					cw := rem[p+1]
					off, sz, next, ok := readContentSpan(rem, p+2)
					if !ok {
						p = len(rem)
						break
					}
					p = next
					if styleDirty {
						sidx = lookupStyle(style, link)
						styleDirty = false
					}
					toks = append(toks, snapCellTok{off: uint32(off), n: uint16(sz), width: cw, style: sidx})
				case sbSpaces:
					if p+1 >= len(rem) {
						p = len(rem)
						break
					}
					n := min(int(rem[p+1]), w-len(toks))
					for range n {
						toks = append(toks, snapCellTok{off: ^uint32(0), n: 1, width: 1, style: 0})
					}
					p += 2
				default:
					off, sz, next, ok := readContentSpan(rem, p)
					if !ok {
						p = len(rem)
						break
					}
					p = next
					if styleDirty {
						sidx = lookupStyle(style, link)
						styleDirty = false
					}
					toks = append(toks, snapCellTok{off: uint32(off), n: uint16(sz), width: 1, style: sidx})
				}
			}

			kept := len(toks)
			for kept > 0 {
				t := &toks[kept-1]
				if t.style != 0 || t.width != 1 || t.n != 1 || (t.off != ^uint32(0) && rem[t.off] != ' ') {
					break
				}
				kept--
			}
			buf = binary.AppendUvarint(buf, uint64(w))
			buf = binary.AppendUvarint(buf, uint64(kept))
			for a := 0; a < kept; {
				st := toks[a].style
				b := a + 1
				for b < kept && toks[b].style == st {
					b++
				}
				buf = binary.AppendUvarint(buf, uint64(st))
				buf = binary.AppendUvarint(buf, uint64(b-a))
				buf = slices.Grow(buf, (b-a)*2)
				for k := a; k < b; k++ {
					t := &toks[k]
					if t.width == 1 && t.n == 1 {
						if t.off == ^uint32(0) {
							buf = append(buf, 5, ' ')
						} else {
							buf = append(buf, 5, rem[t.off])
						}
					} else {
						buf = appendPackedCellContent(buf, int(t.width), rem[t.off:t.off+uint32(t.n)])
					}
				}
				a = b
			}
			i++
		}
	}
	return finishPackedBlob(buf, rows), wraps, pads, true
}

func readContentSpan(data []byte, i int) (off, size, next int, ok bool) {
	if i >= len(data) {
		return 0, 0, i, false
	}
	switch data[i] {
	case sbEmpty:
		return i, 0, i + 1, true
	case sbGrapheme:
		s, next, ok := readString(data, i+1)
		if !ok {
			return 0, 0, i, false
		}
		return next - len(s), len(s), next, true
	case sbStyle, sbLink, sbCell, sbSpaces:
		return 0, 0, i, false
	}
	r, sz := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && sz <= 1 {
		return 0, 0, i, false
	}
	return i, sz, i + sz, true
}

type rawBlobReader struct {
	b   []byte
	pos int
}

func (r *rawBlobReader) uvarint() (uint64, error) {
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

func (r *rawBlobReader) take(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.b) {
		return nil, fmt.Errorf("packed snapshot: %d bytes wanted at byte %d of %d", n, r.pos, len(r.b))
	}
	s := r.b[r.pos : r.pos+n]
	r.pos += n
	return s, nil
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

func appendEncodedContentBytes(buf, content []byte) []byte {
	if len(content) == 1 && content[0] < utf8.RuneSelf {
		return append(buf, content[0])
	}
	if len(content) == 0 {
		return append(buf, sbEmpty)
	}
	r, size := utf8.DecodeRune(content)
	if size == len(content) && !(r == utf8.RuneError && size == 1) {
		return append(buf, content...)
	}
	buf = append(buf, sbGrapheme)
	buf = binary.AppendUvarint(buf, uint64(len(content)))
	return append(buf, content...)
}

func applyScrollbackDirect(term any, blob []byte, skip int, styles []uv.Style, links []uv.Link, rawFg, rawUl []color.Color) (bool, error) {
	e, ok := term.(*Emulator)
	if !ok || e == nil {
		return false, nil
	}
	sb := e.scrs[0].scrollback
	if sb == nil || blob == nil {
		return true, nil
	}
	nStyles := len(styles)
	packed := make([]packedStyle, nStyles)
	for i := range styles {
		packed[i] = sb.packStyle(&styles[i])
	}

	r := &rawBlobReader{b: blob}
	nrows, err := r.uvarint()
	if err != nil {
		return true, err
	}
	if nrows > uint64(len(blob)) {
		return true, fmt.Errorf("packed snapshot: %d rows in %d bytes", nrows, len(blob))
	}

	for y := range int(nrows) {
		width, err := r.uvarint()
		if err != nil {
			return true, err
		}
		kept, err := r.uvarint()
		if err != nil {
			return true, err
		}
		if kept > width {
			return true, fmt.Errorf("packed snapshot: row keeps %d cells of %d", kept, width)
		}
		if width > 1<<16 {
			return true, fmt.Errorf("packed snapshot: row of %d cells", width)
		}
		store := y >= skip && width > 0
		var c *sbChunk
		var data []byte
		if store && !sb.discarded() {
			c = sb.tailChunk()
			data = appendWidth(c.data, int(width))
			clear(sb.lineLinks)
			sb.lineLinks = sb.lineLinks[:0]
		}
		var emittedStyle packedStyle
		var emittedLink uv.Link
		plainBlanks := 0
		for i := uint64(0); i < kept; {
			idx, err := r.uvarint()
			if err != nil {
				return true, err
			}
			if idx >= uint64(nStyles) {
				return true, fmt.Errorf("packed snapshot: style %d of %d", idx, nStyles)
			}
			run, err := r.uvarint()
			if err != nil {
				return true, err
			}
			if run == 0 || i+run > kept {
				return true, fmt.Errorf("packed snapshot: run of %d at cell %d of %d", run, i, kept)
			}
			baseSt := packed[idx]
			baseLink := links[idx]
			isPlainStyle := baseSt == (packedStyle{}) && baseLink == (uv.Link{})
			rem := int(run)
			for rem > 0 {
				if r.pos+2 <= len(blob) && blob[r.pos] == 5 {
					b := blob[r.pos+1]
					if b >= 0x20 && b < 0x7f {
						if c == nil {
							r.pos += 2
							i++
							rem--
							continue
						}
						if isPlainStyle {
							if b == ' ' {
								plainBlanks++
								r.pos += 2
								i++
								rem--
								continue
							}
							if plainBlanks > 0 {
								if emittedStyle != (packedStyle{}) {
									data = appendPackedStyle(data, packedStyle{})
									emittedStyle = packedStyle{}
								}
								if emittedLink != (uv.Link{}) {
									data = sb.appendLink(data, uv.Link{})
									emittedLink = uv.Link{}
								}
								data = appendSpaces(data, plainBlanks)
								plainBlanks = 0
							}
							if emittedStyle != (packedStyle{}) {
								data = appendPackedStyle(data, packedStyle{})
								emittedStyle = packedStyle{}
							}
							if emittedLink != (uv.Link{}) {
								data = sb.appendLink(data, uv.Link{})
								emittedLink = uv.Link{}
							}
							startPos := r.pos
							n := 0
							for n < rem && r.pos+2 <= len(blob) && blob[r.pos] == 5 {
								ch := blob[r.pos+1]
								if ch < 0x20 || ch >= 0x7f {
									break
								}
								r.pos += 2
								n++
							}
							endNonSpace := n
							for endNonSpace > 0 && blob[startPos+(endNonSpace-1)*2+1] == ' ' {
								endNonSpace--
							}
							if endNonSpace > 0 {
								dstOff := len(data)
								data = slices.Grow(data, endNonSpace)[:dstOff+endNonSpace]
								for k := range endNonSpace {
									data[dstOff+k] = blob[startPos+k*2+1]
								}
							}
							plainBlanks += n - endNonSpace
							i += uint64(n)
							rem -= n
							continue
						}
						if plainBlanks > 0 {
							if emittedStyle != (packedStyle{}) {
								data = appendPackedStyle(data, packedStyle{})
								emittedStyle = packedStyle{}
							}
							if emittedLink != (uv.Link{}) {
								data = sb.appendLink(data, uv.Link{})
								emittedLink = uv.Link{}
							}
							data = appendSpaces(data, plainBlanks)
							plainBlanks = 0
						}
						if baseSt != emittedStyle {
							data = appendPackedStyle(data, baseSt)
							emittedStyle = baseSt
						}
						if baseLink != emittedLink {
							data = sb.appendLink(data, baseLink)
							emittedLink = baseLink
						}
						startPos := r.pos
						n := 0
						for n < rem && r.pos+2 <= len(blob) && blob[r.pos] == 5 {
							ch := blob[r.pos+1]
							if ch < 0x20 || ch >= 0x7f {
								break
							}
							r.pos += 2
							n++
						}
						dstOff := len(data)
						data = slices.Grow(data, n)[:dstOff+n]
						for k := range n {
							data[dstOff+k] = blob[startPos+k*2+1]
						}
						i += uint64(n)
						rem -= n
						continue
					}
				}
				hdr, err := r.uvarint()
				if err != nil {
					return true, err
				}
				n := int(hdr >> 2)
				cw := int(hdr & 3)
				if cw == 3 {
					w, err := r.uvarint()
					if err != nil {
						return true, err
					}
					cw = int(w)
				}
				content, err := r.take(n)
				if err != nil {
					return true, err
				}
				i++
				rem--
				if c == nil {
					continue
				}
				if holdsControlBytes(content) {
					content, cw = spaceByteSlice, 1
				}
				st := baseSt
				if len(content) >= 4 && content[0] == 0xf4 && IsKittyPlaceholder(string(content)) {
					uvs := styles[idx]
					uvs.Fg = rawFg[idx]
					uvs.UnderlineColor = rawUl[idx]
					st = sb.packStyle(&uvs)
				}
				if cw == 1 && len(content) == 1 && content[0] == ' ' && st == (packedStyle{}) && baseLink == (uv.Link{}) {
					plainBlanks++
					continue
				}
				if plainBlanks > 0 {
					if emittedStyle != (packedStyle{}) {
						data = appendPackedStyle(data, packedStyle{})
						emittedStyle = packedStyle{}
					}
					if emittedLink != (uv.Link{}) {
						data = sb.appendLink(data, uv.Link{})
						emittedLink = uv.Link{}
					}
					data = appendSpaces(data, plainBlanks)
					plainBlanks = 0
				}
				if st != emittedStyle {
					data = appendPackedStyle(data, st)
					emittedStyle = st
				}
				if baseLink != emittedLink {
					data = sb.appendLink(data, baseLink)
					emittedLink = baseLink
				}
				if cw != 1 {
					data = append(data, sbCell, uint8(max(0, min(cw, 255))))
				}
				data = appendEncodedContentBytes(data, content)
			}
		}
		if c != nil {
			c.data = data
			sb.finishPush(c, 0)
		}
	}
	return true, nil
}

func applyScreenDirect(term any, main bool, blob []byte, width, height int, styles []uv.Style, links []uv.Link, rawFg, rawUl []color.Color) (bool, bool, error) {
	e, ok := term.(*Emulator)
	if !ok || e == nil {
		return false, false, nil
	}
	if blob == nil {
		return false, true, nil
	}
	scr := e.scr
	if main {
		scr = &e.scrs[0]
	}
	g := scr.buf
	nStyles := len(styles)
	styleIDs := make([]uint16, nStyles)
	styleMapped := make([]bool, nStyles)
	mappedGen := g.tabGen
	resolveStyle := func(idx uint64, y, maxExt int) (uint16, bool) {
		if mappedGen != g.tabGen {
			clear(styleMapped)
			mappedGen = g.tabGen
		}
		if styleMapped[idx] {
			return styleIDs[idx], true
		}
		if maxExt > g.ext[y] {
			g.ext[y] = maxExt
		}
		id, ok := g.penStyleID(&styles[idx], &links[idx])
		if mappedGen != g.tabGen {
			clear(styleMapped)
			mappedGen = g.tabGen
		}
		if !ok {
			return 0, false
		}
		styleIDs[idx] = id
		styleMapped[idx] = true
		return id, true
	}

	r := &rawBlobReader{b: blob}
	nrows, err := r.uvarint()
	if err != nil {
		return false, true, err
	}
	if nrows > uint64(len(blob)) {
		return false, true, fmt.Errorf("packed snapshot: %d rows in %d bytes", nrows, len(blob))
	}

	hasRows := false
	for y := range int(nrows) {
		hasRows = true
		rowWidth, err := r.uvarint()
		if err != nil {
			return hasRows, true, err
		}
		kept, err := r.uvarint()
		if err != nil {
			return hasRows, true, err
		}
		if kept > rowWidth {
			return hasRows, true, fmt.Errorf("packed snapshot: row keeps %d cells of %d", kept, rowWidth)
		}
		if rowWidth > 1<<16 {
			return hasRows, true, fmt.Errorf("packed snapshot: row of %d cells", rowWidth)
		}
		inBounds := y < height && y < len(g.rows)
		limit := min(int(rowWidth), min(width, g.width))
		directRow := inBounds && g.prot == nil && g.tail == nil
		var rowCells []cell
		wasLive := false
		prevExt := 0
		if directRow {
			wasLive = g.rows[y].live
			prevExt = g.ext[y]
			if wasLive {
				rowCells = g.rows[y].cells
			}
		}
		maxExt := 0
		allPlain := true
		firstDiff := limit
		lastDiff := 0
		leaveDirect := func(x int) {
			if !directRow {
				return
			}
			gr := &g.rows[y]
			if wasLive && x < prevExt {
				clear(rowCells[x:prevExt])
				if x < firstDiff {
					firstDiff = x
				}
				if prevExt > lastDiff {
					lastDiff = prevExt
				}
			}
			if wasLive {
				gr.wideLo, gr.wideHi = 0, 0
			}
			if firstDiff < lastDiff {
				gr.touch(firstDiff, lastDiff)
				gr.plain = allPlain
			}
			g.ext[y] = maxExt
			directRow = false
		}

		for i := uint64(0); i < kept; {
			idx, err := r.uvarint()
			if err != nil {
				return hasRows, true, err
			}
			if idx >= uint64(nStyles) {
				return hasRows, true, fmt.Errorf("packed snapshot: style %d of %d", idx, nStyles)
			}
			run, err := r.uvarint()
			if err != nil {
				return hasRows, true, err
			}
			if run == 0 || i+run > kept {
				return hasRows, true, fmt.Errorf("packed snapshot: run of %d at cell %d of %d", run, i, kept)
			}
			var runSID uint16
			runSIDReady := false
			rem := int(run)
			for rem > 0 {
				if directRow && inBounds && int(i) < limit && r.pos+2 <= len(blob) && blob[r.pos] == 5 {
					if !runSIDReady {
						if sid, ok := resolveStyle(idx, y, maxExt); ok {
							runSID = sid
							runSIDReady = true
						}
					}
					if runSIDReady {
						x := int(i)
						maxN := min(rem, limit-x)
						startPos := r.pos
						n := 0
						for n < maxN && r.pos+2 <= len(blob) && blob[r.pos] == 5 {
							ch := blob[r.pos+1]
							if ch < 0x20 || ch >= 0x7f {
								break
							}
							r.pos += 2
							n++
						}
						if n > 0 {
							if runSID == 0 {
								for k := range n {
									ch := blob[startPos+k*2+1]
									cx := x + k
									if ch == ' ' {
										if wasLive && cx < prevExt && rowCells[cx] != (cell{}) {
											rowCells[cx] = cell{}
											if cx < firstDiff {
												firstDiff = cx
											}
											if cx+1 > lastDiff {
												lastDiff = cx + 1
											}
										}
										continue
									}
									if rowCells == nil {
										rowCells = g.makeLive(y)
									}
									cc := cell{r: uint32(ch) ^ runeBias}
									if !wasLive || rowCells[cx] != cc {
										rowCells[cx] = cc
										if cx < firstDiff {
											firstDiff = cx
										}
										if cx+1 > lastDiff {
											lastDiff = cx + 1
										}
									}
									maxExt = cx + 1
								}
							} else {
								if rowCells == nil {
									rowCells = g.makeLive(y)
								}
								for k := range n {
									ch := blob[startPos+k*2+1]
									cx := x + k
									cc := cell{r: uint32(ch) ^ runeBias, style: runSID}
									if !wasLive || rowCells[cx] != cc {
										rowCells[cx] = cc
										if cx < firstDiff {
											firstDiff = cx
										}
										if cx+1 > lastDiff {
											lastDiff = cx + 1
										}
									}
								}
								allPlain = false
								maxExt = x + n
							}
							i += uint64(n)
							rem -= n
							continue
						}
					}
				}
				rem--
				hdr, err := r.uvarint()
				if err != nil {
					return hasRows, true, err
				}
				n := int(hdr >> 2)
				cw := int(hdr & 3)
				if cw == 3 {
					w, err := r.uvarint()
					if err != nil {
						return hasRows, true, err
					}
					cw = int(w)
				}
				content, err := r.take(n)
				if err != nil {
					return hasRows, true, err
				}
				x := int(i)
				i++
				if !inBounds || x >= limit {
					continue
				}
				if holdsControlBytes(content) {
					content, cw = spaceByteSlice, 1
				}
				if len(content) == 0 {
					if directRow && wasLive && x < prevExt && rowCells[x] != (cell{}) {
						rowCells[x] = cell{}
						if x < firstDiff {
							firstDiff = x
						}
						if x+1 > lastDiff {
							lastDiff = x + 1
						}
					}
					continue
				}
				if directRow && cw == 1 {
					if len(content) == 1 && content[0] < utf8.RuneSelf {
						if !runSIDReady {
							if sid, ok := resolveStyle(idx, y, maxExt); ok {
								runSID = sid
								runSIDReady = true
							}
						}
						if runSIDReady {
							if content[0] == ' ' && runSID == 0 {
								if wasLive && x < prevExt && rowCells[x] != (cell{}) {
									rowCells[x] = cell{}
									if x < firstDiff {
										firstDiff = x
									}
									if x+1 > lastDiff {
										lastDiff = x + 1
									}
								}
								continue
							}
							if rowCells == nil {
								rowCells = g.makeLive(y)
							}
							cc := cell{r: uint32(content[0]) ^ runeBias, style: runSID}
							if !wasLive || rowCells[x] != cc {
								rowCells[x] = cc
								if x < firstDiff {
									firstDiff = x
								}
								if x+1 > lastDiff {
									lastDiff = x + 1
								}
							}
							allPlain = allPlain && runSID == 0
							maxExt = x + 1
							continue
						}
					} else if !(len(content) >= 4 && content[0] == 0xf4 && IsKittyPlaceholder(string(content))) {
						if rv, sz := utf8.DecodeRune(content); sz == len(content) && (rv != utf8.RuneError || sz > 1) {
							if !runSIDReady {
								if sid, ok := resolveStyle(idx, y, maxExt); ok {
									runSID = sid
									runSIDReady = true
								}
							}
							if runSIDReady {
								if rowCells == nil {
									rowCells = g.makeLive(y)
								}
								cc := cell{r: uint32(rv) ^ runeBias, style: runSID}
								if !wasLive || rowCells[x] != cc {
									rowCells[x] = cc
									if x < firstDiff {
										firstDiff = x
									}
									if x+1 > lastDiff {
										lastDiff = x + 1
									}
								}
								allPlain = false
								maxExt = x + 1
								continue
							}
						}
					}
				}
				leaveDirect(x)
				var s string
				if len(content) == 1 && content[0] < utf8.RuneSelf {
					s = asciiStr[content[0]]
				} else {
					s = string(content)
				}
				uvc := uv.Cell{Content: s, Width: cw, Style: styles[idx], Link: links[idx]}
				if len(content) >= 4 && content[0] == 0xf4 && IsKittyPlaceholder(s) {
					uvc.Style.Fg = rawFg[idx]
					uvc.Style.UnderlineColor = rawUl[idx]
				}
				scr.SetCell(x, y, &uvc)
			}
		}
		if directRow {
			gr := &g.rows[y]
			end := min(int(kept), limit)
			if wasLive && end < prevExt {
				clear(rowCells[end:prevExt])
				if end < firstDiff {
					firstDiff = end
				}
				if prevExt > lastDiff {
					lastDiff = prevExt
				}
			}
			if wasLive {
				gr.wideLo, gr.wideHi = 0, 0
			}
			if firstDiff < lastDiff {
				gr.touch(firstDiff, lastDiff)
				gr.plain = allPlain
			}
			g.ext[y] = maxExt
		}
		if inBounds && !directRow && int(kept) < limit {
			for x := int(kept); x < limit; x++ {
				scr.SetCell(x, y, &uv.EmptyCell)
			}
		}
	}
	return hasRows, true, nil
}
