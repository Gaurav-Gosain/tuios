package snapshot

import (
	"strconv"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

// Replay turns a State into the bytes that paint it on a fresh
// xterm-compatible emulator of the same size. A client that is not written in
// Go cannot read a State, and every terminal emulator can read bytes. In tuios
// it is the SNAP frame of stream-pane.
//
// What it reproduces:
//
//   - The scrollback rows the state carries, above the screen they belong
//     to, by printing them from the top and letting them scroll off.
//   - Every cell's text, colours and attributes. A palette colour stays a
//     palette index and a truecolour stays truecolour, so the client's theme
//     applies the way it does to live output. Hyperlinks travel as OSC 8.
//   - Soft wraps: a wrapped row is printed to its last column and the next
//     row continues it, so the client emulator marks the row as wrapped too.
//   - The alternate screen: the main screen is painted first, then 1049
//     switches to the alternate one and paints it, so quitting the program
//     brings the shell's screen back.
//   - The cursor position, its shape and its visibility, a pending wrap, the
//     pen, the scroll region (top and bottom margins), the character sets,
//     the kitty keyboard flags, modifyOtherKeys, and the DEC modes that
//     change what the client must send: application cursor keys, the keypad
//     mode, bracketed paste, focus reports, every mouse tracking mode and its
//     encodings, and alternate scroll.
//   - The tab stops, the window title, insert mode (IRM) and newline mode
//     (LNM).
//   - The cursor DECSC or SCOSC saved, with its pen. The keyframe a TRP
//     server sends starts with RIS, which drops the client's saved cursor.
//     chafa saves the cursor once and restores it before each frame of an
//     animation, so without it each frame lands where the last one ended.
//   - The sequence the daemon's parser was in the middle of, last, so the
//     stream that follows the snapshot finishes it.
//
// The tuios-gpui renderer primes each pane with the same bytes, through
// tuios gui-bridge (Replay), so one encoder serves both.
//
// What it does not: left and right margins, the origin mode, pending wrap and
// character sets of the saved cursor, protected cells, the character REP repeats, the title stack and the
// colours the guest set with OSC 4, 10, 11 and 12. They decide how later
// output is painted, and a phone that misses them paints a rare sequence
// differently until the next snapshot; the input it sends is the same.
//
// The state may be packed, as one read off the wire is. It is not changed.
func Replay(st *State) []byte {
	if st == nil {
		return nil
	}
	if st.Packed() {
		return replayPacked(st)
	}
	return replay(st)
}

type replayStyle struct {
	raw        StyleState
	linkURL    string
	linkParams string
	sgr        []byte
	isZero     bool
	built      bool
}

func (rs *replayStyle) ensure() {
	if rs.built {
		return
	}
	rs.built = true
	rs.linkURL, rs.linkParams = safeLink(rs.raw.LinkURL, rs.raw.LinkParams)
	rs.isZero = rs.raw == (StyleState{})
	var buf [64]byte
	b := appendSGR(buf[:0], rs.raw)
	rs.sgr = append([]byte(nil), b...)
}

type rawCell struct {
	off   uint32
	n     uint16
	width uint16
	style uint32
}

const rawCellSpace = ^uint32(0)

func peekRowWidth(blob []byte, pos int) int {
	r := byteReader{b: blob, pos: pos}
	w, err := r.uvarint()
	if err != nil {
		return 0
	}
	return int(w)
}

func peekFirstRowWidth(blob []byte) int {
	if blob == nil {
		return 0
	}
	r := byteReader{b: blob}
	nrows, err := r.uvarint()
	if err != nil || nrows == 0 {
		return 0
	}
	w, err := r.uvarint()
	if err != nil {
		return 0
	}
	return int(w)
}

func replayPacked(st *State) []byte {
	if !st.IsAltScreen && st.PackedMain != nil {
		if err := checkPackedBytes(st.PackedMain, len(st.Styles)); err != nil {
			return nil
		}
	}
	sbCount := packedRowCount(st.PackedScrollback)
	mainBlob := st.PackedScreen
	mainHasWraps := true
	if st.IsAltScreen && st.PackedMain != nil {
		mainBlob = st.PackedMain
		mainHasWraps = false
	}
	mainCount := packedRowCount(mainBlob)

	styles := make([]replayStyle, len(st.Styles))
	for i := range st.Styles {
		styles[i].raw = st.Styles[i]
		styles[i].isZero = st.Styles[i] == (StyleState{})
	}

	out := make([]byte, 0, st.Width*(st.Height+sbCount)*2)
	w := &vtWriter{b: out, width: st.Width, styles: styles, curIdx: -1}
	w.b = append(w.b, "\x1b[0m\x1b[?7h\x1b[H"...)

	sbWraps := wrapFlags(st.ScrollbackWraps, sbCount)
	scrCount := packedRowCount(st.PackedScreen)
	scrWraps := wrapFlags(st.ScreenWraps, scrCount)
	firstMainWidth := peekFirstRowWidth(mainBlob)
	totalMainRows := sbCount + mainCount

	var rowBuf []rawCell
	var pendingCell CellState
	hasPending := false
	wantPending := st.PendingWrap && st.CursorX >= 0 && st.CursorX == st.Width-1

	walkBlob := func(blob []byte, onRow func(y, rowWidth int, blob []byte, cells []rawCell, nextWidth int)) error {
		if blob == nil {
			return nil
		}
		r := byteReader{b: blob}
		nrows, err := r.uvarint()
		if err != nil {
			return err
		}
		if nrows > uint64(len(blob)) {
			return errMalformedPacked
		}
		nStyles := uint64(len(styles))
		for y := range int(nrows) {
			width, err := r.uvarint()
			if err != nil {
				return err
			}
			kept, err := r.uvarint()
			if err != nil {
				return err
			}
			if kept > width || width > 1<<16 {
				return errMalformedPacked
			}
			if cap(rowBuf) < int(kept) {
				rowBuf = make([]rawCell, kept)
			}
			row := rowBuf[:kept]
			for i := uint64(0); i < kept; {
				idx, err := r.uvarint()
				if err != nil {
					return err
				}
				if idx >= nStyles {
					return errMalformedPacked
				}
				run, err := r.uvarint()
				if err != nil {
					return err
				}
				if run == 0 || i+run > kept {
					return errMalformedPacked
				}
				stIdx := uint32(idx)
				rem := int(run)
				for rem > 0 {
					if r.pos+2 <= len(blob) && blob[r.pos] == 5 {
						ch := blob[r.pos+1]
						if ch >= 0x20 && ch < 0x7f {
							for rem > 0 && r.pos+2 <= len(blob) && blob[r.pos] == 5 {
								ch = blob[r.pos+1]
								if ch < 0x20 || ch >= 0x7f {
									break
								}
								row[i] = rawCell{off: uint32(r.pos + 1), n: 1, width: 1, style: stIdx}
								r.pos += 2
								i++
								rem--
							}
							continue
						}
					}
					hdr, err := r.uvarint()
					if err != nil {
						return err
					}
					n := int(hdr >> 2)
					cw := int(hdr & 3)
					if cw == 3 {
						ww, err := r.uvarint()
						if err != nil {
							return err
						}
						cw = int(ww)
					}
					off := r.pos
					content, err := r.take(n)
					if err != nil {
						return err
					}
					if holdsControlBytes(content) {
						row[i] = rawCell{off: rawCellSpace, n: 1, width: 1, style: stIdx}
					} else {
						row[i] = rawCell{off: uint32(off), n: uint16(n), width: uint16(cw), style: stIdx}
					}
					i++
					rem--
				}
			}
			nextW := 0
			if y+1 < int(nrows) {
				nextW = peekRowWidth(blob, r.pos)
			}
			onRow(y, int(width), blob, row, nextW)
		}
		return nil
	}

	if err := walkBlob(st.PackedScrollback, func(y, rowWidth int, blob []byte, keptCells []rawCell, nextW int) {
		if y+1 == sbCount && mainCount > 0 {
			nextW = firstMainWidth
		}
		wrapped := y < len(sbWraps) && sbWraps[y] && y+1 < totalMainRows && nextW > 0
		lead := y > 0 && y-1 < len(sbWraps) && sbWraps[y-1]
		w.packedRow(rowWidth, blob, keptCells, wrapped, lead, true)
		if y+1 < totalMainRows && !wrapped {
			w.resetPen()
			w.b = append(w.b, "\r\n"...)
		}
	}); err != nil {
		return nil
	}

	if err := walkBlob(mainBlob, func(j, rowWidth int, blob []byte, keptCells []rawCell, nextW int) {
		i := sbCount + j
		wrapped := mainHasWraps && j < len(scrWraps) && scrWraps[j] && i+1 < totalMainRows && nextW > 0
		var prevWrap bool
		if j == 0 {
			prevWrap = sbCount > 0 && sbCount-1 < len(sbWraps) && sbWraps[sbCount-1]
		} else {
			prevWrap = mainHasWraps && j-1 < len(scrWraps) && scrWraps[j-1]
		}
		lead := i > 0 && prevWrap
		if !st.IsAltScreen && wantPending && j == st.CursorY && st.CursorX < rowWidth {
			if st.CursorX < len(keptCells) {
				rc := keptCells[st.CursorX]
				var s string
				if rc.off == rawCellSpace {
					s = " "
				} else {
					s = string(blob[rc.off : rc.off+uint32(rc.n)])
				}
				pendingCell = CellState{Content: s, Width: int(rc.width), StyleState: styles[rc.style].raw}
			} else {
				pendingCell = blankCellState
			}
			hasPending = true
		}
		w.packedRow(rowWidth, blob, keptCells, wrapped, lead, false)
		if i+1 < totalMainRows && !wrapped {
			w.resetPen()
			w.b = append(w.b, "\r\n"...)
		}
	}); err != nil {
		return nil
	}
	w.resetPen()

	if st.IsAltScreen {
		if c := st.MainSavedCursor; c != nil {
			w.cup(c.X, c.Y)
		}
		w.kittyStack(st.KittyKbdMainStack)
		alt := "1049"
		switch {
		case st.Modes[1047]:
			alt = "1047"
		case st.Modes[47]:
			alt = "47"
		}
		w.b = append(w.b, "\x1b[?"...)
		w.b = append(w.b, alt...)
		w.b = append(w.b, 'h')
		if err := walkBlob(st.PackedScreen, func(y, rowWidth int, blob []byte, keptCells []rawCell, _ int) {
			w.resetPen()
			w.cup(0, y)
			if wantPending && y == st.CursorY && st.CursorX < rowWidth {
				if st.CursorX < len(keptCells) {
					rc := keptCells[st.CursorX]
					var s string
					if rc.off == rawCellSpace {
						s = " "
					} else {
						s = string(blob[rc.off : rc.off+uint32(rc.n)])
					}
					pendingCell = CellState{Content: s, Width: int(rc.width), StyleState: styles[rc.style].raw}
				} else {
					pendingCell = blankCellState
				}
				hasPending = true
			}
			w.packedRow(rowWidth, blob, keptCells, false, false, false)
		}); err != nil {
			return nil
		}
		w.resetPen()
	}

	w.finishTrailer(st, hasPending, pendingCell)
	return w.b
}

var errMalformedPacked = errSentinel("malformed packed snapshot")

type errSentinel string

func (e errSentinel) Error() string { return string(e) }

func replay(st *State) []byte {
	if st == nil {
		return nil
	}
	out := make([]byte, 0, st.Width*(st.Height+len(st.Scrollback))*2)
	w := &vtWriter{b: out, width: st.Width, curIdx: -1}

	w.b = append(w.b, "\x1b[0m\x1b[?7h\x1b[H"...)

	main, mainWraps := st.Screen, wrapFlags(st.ScreenWraps, len(st.Screen))
	if st.IsAltScreen && st.MainScreen != nil {
		main, mainWraps = st.MainScreen, make([]bool, len(st.MainScreen))
	}
	rows := make([][]CellState, 0, len(st.Scrollback)+len(main))
	rows = append(rows, st.Scrollback...)
	rows = append(rows, main...)
	wraps := append(wrapFlags(st.ScrollbackWraps, len(st.Scrollback)), mainWraps...)
	w.whole = len(st.Scrollback)
	w.rows(rows, wraps, false)
	w.whole = 0

	if st.IsAltScreen {
		if c := st.MainSavedCursor; c != nil {
			w.cup(c.X, c.Y)
		}
		w.kittyStack(st.KittyKbdMainStack)
		alt := "1049"
		switch {
		case st.Modes[1047]:
			alt = "1047"
		case st.Modes[47]:
			alt = "47"
		}
		w.b = append(w.b, "\x1b[?"...)
		w.b = append(w.b, alt...)
		w.b = append(w.b, 'h')
		w.rows(st.Screen, wrapFlags(st.ScreenWraps, len(st.Screen)), true)
	}

	var pendingCell CellState
	hasPending := false
	if st.PendingWrap && st.CursorX == st.Width-1 && st.CursorY < len(st.Screen) {
		if row := st.Screen[st.CursorY]; st.CursorX < len(row) {
			pendingCell = row[st.CursorX]
			hasPending = true
		}
	}
	w.finishTrailer(st, hasPending, pendingCell)
	return w.b
}

func (w *vtWriter) finishTrailer(st *State, hasPending bool, pendingCell CellState) {
	if len(st.TabStops) > 0 {
		w.b = append(w.b, "\x1b[3g"...)
		for _, x := range tabStopCols(st.TabStops) {
			if x < st.Width {
				w.cup(x, 0)
				w.b = append(w.b, "\x1bH"...)
			}
		}
	}

	top := 0
	if m := st.Margins; len(m) == 4 && m[3] > 0 {
		top = m[1]
		w.b = append(w.b, "\x1b["...)
		w.b = strconv.AppendInt(w.b, int64(m[1]+1), 10)
		w.b = append(w.b, ';')
		w.b = strconv.AppendInt(w.b, int64(m[1]+m[3]), 10)
		w.b = append(w.b, 'r')
	}

	if c := st.SavedCursor; c != nil && !defaultSaved(c) {
		w.cup(c.X, c.Y)
		if c.Pen != nil {
			w.pen(*c.Pen)
		}
		w.b = append(w.b, "\x1b7"...)
		w.resetPen()
	}

	cy := st.CursorY
	if st.Modes[6] {
		w.b = append(w.b, "\x1b[?6h"...)
		cy -= top
	}

	w.cup(st.CursorX, cy)
	if hasPending && pendingCell.Width != 0 {
		w.cell(pendingCell)
		w.resetPen()
	}

	w.b = charsets(w.b, st.Charsets)
	w.b = decModes(w.b, st.Modes)
	w.kittyStack(st.KittyKbdStack)
	if st.ModifyOtherKeysKnown && st.ModifyOtherKeys > 0 {
		w.b = append(w.b, "\x1b[>4;"...)
		w.b = strconv.AppendInt(w.b, int64(st.ModifyOtherKeys), 10)
		w.b = append(w.b, 'm')
	}
	if st.CursorShape > 0 {
		w.b = append(w.b, "\x1b["...)
		w.b = strconv.AppendInt(w.b, int64(st.CursorShape), 10)
		w.b = append(w.b, " q"...)
	}
	if st.Pen != nil {
		w.pen(*st.Pen)
	}
	if st.TitlesKnown {
		w.b = append(w.b, "\x1b]2;"...)
		w.b = append(w.b, st.Title...)
		w.b = append(w.b, "\x1b\\"...)
	}
	for _, m := range [2]int{4, 20} {
		if on, ok := st.ANSIModes[m]; ok {
			w.b = append(w.b, "\x1b["...)
			w.b = strconv.AppendInt(w.b, int64(m), 10)
			if on {
				w.b = append(w.b, 'h')
			} else {
				w.b = append(w.b, 'l')
			}
		}
	}
	if len(st.PendingInput) <= vt.MaxPendingInput {
		w.b = append(w.b, st.PendingInput...)
	}
}

type vtWriter struct {
	b      []byte
	width  int
	styles []replayStyle
	cur    StyleState
	curIdx int
	set    bool
	whole  int
}

func (w *vtWriter) packedRow(rowWidth int, blob []byte, kept []rawCell, full, lead, whole bool) {
	n := min(rowWidth, w.width)
	if whole {
		n = rowWidth
	}
	end := n
	if !full {
		end = min(len(kept), n)
		for end > 0 {
			rc := kept[end-1]
			isBlank := w.styles[rc.style].isZero && (rc.n == 0 || (rc.n == 1 && (rc.off == rawCellSpace || blob[rc.off] == ' ')))
			if !isBlank {
				break
			}
			end--
		}
		if lead && end == 0 && n > 0 {
			end = 1
		}
	}
	kEnd := min(end, len(kept))
	for x := 0; x < kEnd; {
		rc := kept[x]
		if rc.width == 0 && rc.n == 0 && x > 0 && kept[x-1].width > 1 {
			x++
			continue
		}
		if !whole && rc.width > 1 && x+int(rc.width) > w.width {
			w.penIdx(rc.style)
			w.b = append(w.b, ' ')
			x++
			continue
		}
		st := rc.style
		w.penIdx(st)
		if rc.n == 1 && rc.width == 1 && rc.off != rawCellSpace {
			for x < kEnd {
				c := kept[x]
				if c.style != st || c.n != 1 || c.width != 1 || c.off == rawCellSpace {
					break
				}
				w.b = append(w.b, blob[c.off])
				x++
			}
			continue
		}
		if rc.n == 0 || rc.off == rawCellSpace {
			w.b = append(w.b, ' ')
		} else {
			w.b = append(w.b, blob[rc.off:rc.off+uint32(rc.n)]...)
		}
		x++
	}
	if kEnd < end {
		w.penIdx(0)
		for range end - kEnd {
			w.b = append(w.b, ' ')
		}
	}
}

func (w *vtWriter) penIdx(idx uint32) {
	if w.set && w.curIdx == int(idx) {
		return
	}
	rs := &w.styles[idx]
	if w.set && rs.raw == w.cur {
		w.curIdx = int(idx)
		return
	}
	rs.ensure()
	if rs.linkURL != w.cur.LinkURL || rs.linkParams != w.cur.LinkParams {
		w.b = append(w.b, "\x1b]8;"...)
		w.b = append(w.b, rs.linkParams...)
		w.b = append(w.b, ';')
		w.b = append(w.b, rs.linkURL...)
		w.b = append(w.b, "\x1b\\"...)
	}
	w.b = append(w.b, rs.sgr...)
	w.cur = rs.raw
	w.cur.LinkURL, w.cur.LinkParams = rs.linkURL, rs.linkParams
	w.curIdx = int(idx)
	w.set = true
}

func (w *vtWriter) rows(rows [][]CellState, wraps []bool, absolute bool) {
	for i, row := range rows {
		if absolute {
			w.resetPen()
			w.cup(0, i)
		}
		wrapped := !absolute && i < len(wraps) && wraps[i] && i+1 < len(rows) && len(rows[i+1]) > 0
		w.row(row, wrapped, !absolute && i > 0 && i-1 < len(wraps) && wraps[i-1], !absolute && i < w.whole)
		if absolute || i == len(rows)-1 || wrapped {
			continue
		}
		w.resetPen()
		w.b = append(w.b, "\r\n"...)
	}
	w.resetPen()
}

func (w *vtWriter) row(row []CellState, full, lead, whole bool) {
	n := min(len(row), w.width)
	if whole {
		n = len(row)
	}
	end := n
	if !full {
		for end > 0 && blankCell(row[end-1]) {
			end--
		}
		if lead && end == 0 && n > 0 {
			end = 1
		}
	}
	for x := 0; x < end; x++ {
		c := row[x]
		if c.Width == 0 && c.Content == "" && x > 0 && row[x-1].Width > 1 {
			continue
		}
		if !whole && c.Width > 1 && x+c.Width > w.width {
			c = CellState{Content: " ", Width: 1, StyleState: c.StyleState}
		}
		w.cell(c)
	}
}

func (w *vtWriter) cell(c CellState) {
	if !w.set || c.StyleState != w.cur {
		w.pen(c.StyleState)
	}
	if c.Content == "" {
		w.b = append(w.b, ' ')
		return
	}
	w.b = append(w.b, c.Content...)
}

func blankCell(c CellState) bool {
	return (c.Content == "" || c.Content == " ") && c.StyleState == (StyleState{})
}

func (w *vtWriter) cup(x, y int) {
	w.b = append(w.b, "\x1b["...)
	w.b = strconv.AppendInt(w.b, int64(y+1), 10)
	w.b = append(w.b, ';')
	w.b = strconv.AppendInt(w.b, int64(x+1), 10)
	w.b = append(w.b, 'H')
}

func defaultSaved(c *SavedCursorState) bool {
	return c.X == 0 && c.Y == 0 && (c.Pen == nil || *c.Pen == StyleState{}) && !c.Origin && !c.PendingWrap
}

func (w *vtWriter) resetPen() {
	if !w.set {
		return
	}
	if w.cur.LinkURL != "" {
		w.b = append(w.b, "\x1b]8;;\x1b\\"...)
	}
	w.b = append(w.b, "\x1b[0m"...)
	w.cur, w.curIdx, w.set = StyleState{}, -1, false
}

var replayAttrs = [...]struct {
	bit  uint8
	code string
}{
	{uv.AttrBold, ";1"}, {uv.AttrFaint, ";2"}, {uv.AttrItalic, ";3"},
	{uv.AttrBlink, ";5"}, {uv.AttrRapidBlink, ";6"}, {uv.AttrReverse, ";7"},
	{uv.AttrConceal, ";8"}, {uv.AttrStrikethrough, ";9"},
}

func appendSGR(b []byte, s StyleState) []byte {
	b = append(b, "\x1b[0"...)
	if s.Attrs != 0 {
		for _, a := range replayAttrs {
			if s.Attrs&a.bit != 0 {
				b = append(b, a.code...)
			}
		}
	}
	switch {
	case s.Underline == 1:
		b = append(b, ";4"...)
	case s.Underline > 1:
		b = append(b, ";4:"...)
		b = strconv.AppendInt(b, int64(s.Underline), 10)
	}
	b = appendSGRColor(b, s.FgColor, 30, 90, ";38")
	b = appendSGRColor(b, s.BgColor, 40, 100, ";48")
	b = appendSGRColor(b, s.UlColor, -1, -1, ";58")
	return append(b, 'm')
}

func (w *vtWriter) pen(s StyleState) {
	s.LinkURL, s.LinkParams = safeLink(s.LinkURL, s.LinkParams)
	if s.LinkURL != w.cur.LinkURL || s.LinkParams != w.cur.LinkParams {
		w.b = append(w.b, "\x1b]8;"...)
		w.b = append(w.b, s.LinkParams...)
		w.b = append(w.b, ';')
		w.b = append(w.b, s.LinkURL...)
		w.b = append(w.b, "\x1b\\"...)
	}
	w.b = appendSGR(w.b, s)
	w.cur, w.curIdx, w.set = s, -1, true
}

func appendSGRColor(b []byte, wire string, base, bright int, ext string) []byte {
	if len(wire) < 2 {
		return b
	}
	switch wire[0] {
	case 'a', 'i':
		n, err := strconv.Atoi(wire[1:])
		if err != nil || n < 0 || n > 255 {
			return b
		}
		switch {
		case wire[0] == 'a' && base >= 0 && n < 8:
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(base+n), 10)
		case wire[0] == 'a' && bright >= 0 && n < 16:
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(bright+n-8), 10)
		default:
			b = append(b, ext...)
			b = append(b, ";5;"...)
			b = strconv.AppendInt(b, int64(n), 10)
		}
	case '#':
		if len(wire) != 7 {
			return b
		}
		b = append(b, ext...)
		b = append(b, ";2"...)
		for i := range 3 {
			hi, lo := hexNibble(wire[1+2*i]), hexNibble(wire[2+2*i])
			if hi < 0 || lo < 0 {
				return b
			}
			b = append(b, ';')
			b = strconv.AppendInt(b, int64(hi<<4|lo), 10)
		}
	}
	return b
}

func (w *vtWriter) kittyStack(stack []int) {
	for i, flags := range stack {
		if i == 0 {
			w.b = append(w.b, "\x1b[="...)
			w.b = strconv.AppendInt(w.b, int64(flags), 10)
			w.b = append(w.b, ";1u"...)
			continue
		}
		w.b = append(w.b, "\x1b[>"...)
		w.b = strconv.AppendInt(w.b, int64(flags), 10)
		w.b = append(w.b, 'u')
	}
}

func charsets(b []byte, cs []int) []byte {
	if len(cs) != 6 {
		return b
	}
	intro := [4]byte{'(', ')', '*', '+'}
	for i := range 4 {
		if c := cs[i]; c != 0 && c != 'B' && c > ' ' && c < 0x7f {
			b = append(b, 0x1b, intro[i], byte(c))
		}
	}
	switch cs[4] {
	case 1:
		b = append(b, 0x0e)
	case 2:
		b = append(b, "\x1bn"...)
	case 3:
		b = append(b, "\x1bo"...)
	}
	return b
}

var snapshotModes = []int{
	1,
	7,
	25,
	9,
	1000,
	1002,
	1003,
	1004,
	1005,
	1006,
	1015,
	1016,
	1007,
	2004,
}

func decModes(b []byte, modes map[int]bool) []byte {
	for _, want := range [2]bool{false, true} {
		for _, m := range snapshotModes {
			on, ok := modes[m]
			if !ok || on != want {
				continue
			}
			b = append(b, "\x1b[?"...)
			b = strconv.AppendInt(b, int64(m), 10)
			if on {
				b = append(b, 'h')
			} else {
				b = append(b, 'l')
			}
		}
	}
	if on, ok := modes[66]; ok {
		if on {
			b = append(b, "\x1b="...)
		} else {
			b = append(b, "\x1b>"...)
		}
	}
	return b
}
