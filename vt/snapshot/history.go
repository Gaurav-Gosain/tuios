package snapshot

import (
	"bytes"
	"encoding/binary"
	"slices"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

// History is a pane's history as read from its emulator for saving, before
// it is packed. The screen rows are copies cut to their used cells. The history
// rows are a copy of the emulator's encoded lines, a byte or so a cell, which
// state decodes a row at a time after the emulator's lock is released.
//
// They were decoded under the lock into rows of 112-byte cells: 1000 rows of
// a 200-column pane were 26 MB and 12 ms of a pane's output held up, and a
// save of 20 busy panes allocated 562 MB.
type History struct {
	width, height int
	cursorY       int
	screen        []uv.Line
	screenFlags   []rowFlags
	history       *vt.ScrollbackCopy
	first         int64
	numbered      bool
}

// CaptureHistory reads the main screen and up to lines history rows, for a
// history saved to disk. The caller holds the emulator's lock for this call
// only. See History.State for the rest.
//
// A full-screen program on the alternate screen at the moment of the save is
// left out. Its screen is gone the moment the program is, and what the user
// had before it, the shell's screen, is the main one.
func CaptureHistory(t vt.Terminal, lines int) *History {
	w, h := t.Width(), t.Height()
	r := &History{width: w, height: h, cursorY: t.CursorPosition().Y}
	at := t.CellAt
	if t.IsAltScreen() {
		at = t.MainCellAt
		r.cursorY = -1
	} else {
		r.screenFlags = make([]rowFlags, h)
		for y := range h {
			r.screenFlags[y] = screenRowFlags(t, y)
		}
	}
	r.screen = make([]uv.Line, h)
	rows, _ := t.(interface{ CopyMainRow(int, uv.Line) })
	tails, _ := t.(interface{ MainRowTail(int) uv.Line })
	scratch := make(uv.Line, w)
	for y := range h {
		row := scratch[:w]
		clear(row)
		if rows != nil {
			rows.CopyMainRow(y, row)
		} else {
			for x := range w {
				if c := at(x, y); c != nil {
					row[x] = *c
				} else {
					row[x] = uv.EmptyCell
				}
			}
		}
		for x := range row {
			vt.BlankSixelCell(&row[x])
		}
		if tails != nil {
			for _, c := range tails.MainRowTail(y) {
				vt.BlankSixelCell(&c)
				row = append(row, c)
			}
		}
		r.screen[y] = slices.Clone(row[:usedCells(row)])
		scratch = row
	}
	n := t.ScrollbackLen()
	from := max(n-max(lines, 0), 0)
	r.history = t.CopyScrollback(from, n)
	if base, ok := t.ScrollbackBase(); ok {
		r.first, r.numbered = base+int64(from), true
	}
	return r
}

// Len is how many history rows were read.
func (r *History) Len() int { return r.history.Len() }

// State packs the screen and the newest lines of the history rows into a
// packed State, the form a saved history holds. It packs the rows without
// decoding them into cells, unless a row holds a sixel image, which the saved
// history leaves blank. It reads nothing from the
// emulator, so it can run after the emulator's lock is released.
func (r *History) State(lines int) *State {
	held := r.history.Len()
	lines = min(max(lines, 0), held)
	first := held - lines
	st := &State{
		Width:         r.width,
		Height:        r.height,
		CursorY:       r.cursorY,
		ScrollbackLen: lines,
	}
	if r.numbered {
		st.ScrollbackBase, st.ScrollbackNumbered = r.first+int64(first), true
	}
	st.ScreenWraps, st.ScreenPads = rowFlagBits(r.screenFlags)
	flags := make([]rowFlags, lines)
	for k := range flags {
		flags[k] = newRowFlags(r.history.Wrapped(first+k), r.history.Padded(first+k))
	}
	st.ScrollbackWraps, st.ScrollbackPads = rowFlagBits(flags)
	colors := colorWireCache{}
	p := newRowPacker()
	var row []CellState
	add := func(b *packedRows, line uv.Line, width int) {
		row = row[:0]
		for x := range line {
			row = append(row, colors.cellState(&line[x]))
		}
		for len(row) < width {
			row = append(row, blankCellState)
		}
		b.add(p, row)
	}
	b := newPackedRows(len(r.screen) * 32)
	for _, line := range r.screen {
		add(&b, line, r.width)
	}
	st.PackedScreen = b.blob()
	if first == 0 {
		blob, _, _, _ := packHistory(p, colors, r.history, nil)
		if !bytes.Contains(blob, []byte(vt.SixelMarkerLead)) {
			st.PackedScrollback, st.Styles = blob, p.styles
			return st
		}
	}
	b = newPackedRows(lines * 32)
	r.history.Rows(first, held, func(_ int, line uv.Line) bool {
		for x := range line {
			vt.BlankSixelCell(&line[x])
		}
		add(&b, line[:usedCells(line)], len(line))
		return true
	})
	st.PackedScrollback = b.blob()
	st.Styles = p.styles
	return st
}

// ApplyHistory lays a saved history (History.State) into a new emulator: the
// saved history rows go into its history, the saved screen's used rows onto
// its screen, and the cursor under them, where the caller writes a divider.
// It returns the error of a state that does not unpack, and then changes
// nothing.
//
// The emulator is at the saved size while this happens, and the caller
// resizes it afterwards, so a pane that comes back at another width reflows
// the restored screen through the emulator's own reflow rather than being
// cut. The pure emulator keeps the older history at its saved width.
func ApplyHistory(t vt.Terminal, st *State) error {
	if st == nil {
		return nil
	}
	if st.Packed() {
		return applyPackedHistory(t, st)
	}
	rows := st.Scrollback
	wraps := wrapFlags(st.ScrollbackWraps, len(st.Scrollback))
	pads := wrapFlags(st.ScrollbackPads, len(st.Scrollback))
	used := -1
	for y, row := range st.Screen {
		if !blankRow(row) {
			used = y
		}
	}
	if st.CursorY >= 0 && st.CursorY < len(st.Screen) && st.CursorY > used {
		used = st.CursorY
	}
	screenWraps := wrapFlags(st.ScreenWraps, len(st.Screen))
	rows = append(rows[:len(rows):len(rows)], st.Screen[:used+1]...)
	wraps = append(wraps, screenWraps[:used+1]...)
	pads = append(pads, wrapFlags(st.ScreenPads, len(st.Screen))[:used+1]...)
	if len(wraps) > 0 {
		wraps[len(wraps)-1] = false
	}

	keep := min(len(rows), max(st.Height-2, 0))
	split := len(rows) - keep
	for i := len(rows) - 1; i >= split; i-- {
		if rowExtent(rows[i]) > st.Width {
			split = i + 1
			break
		}
	}
	keep = len(rows) - split
	out := &State{
		Width:              st.Width,
		Height:             st.Height,
		CursorX:            0,
		CursorY:            keep,
		ScrollbackLen:      split,
		Scrollback:         rows[:split],
		Screen:             rows[split:],
		ScrollbackBase:     st.ScrollbackBase,
		ScrollbackNumbered: st.ScrollbackNumbered,
	}
	out.ScrollbackWraps = wrapBits(wraps[:split])
	out.ScreenWraps = wrapBits(wraps[split:])
	out.ScrollbackPads = wrapBits(pads[:split])
	out.ScreenPads = wrapBits(pads[split:])
	return Apply(t, out)
}

func applyPackedHistory(t vt.Terminal, st *State) error {
	if err := checkPackedBytes(st.PackedMain, len(st.Styles)); err != nil {
		return err
	}
	zeroStyle := make([]bool, len(st.Styles))
	for i := range st.Styles {
		zeroStyle[i] = st.Styles[i] == (StyleState{})
	}
	scrSpans, err := scanPackedRows(st.PackedScreen, zeroStyle)
	if err != nil {
		return err
	}
	sbSpans, err := scanPackedRows(st.PackedScrollback, zeroStyle)
	if err != nil {
		return err
	}
	nScroll, nScreen := len(sbSpans), len(scrSpans)
	used := -1
	for y, sp := range scrSpans {
		if sp.extent > 0 {
			used = y
		}
	}
	if st.CursorY >= 0 && st.CursorY < nScreen && st.CursorY > used {
		used = st.CursorY
	}
	usedRows := used + 1
	total := nScroll + usedRows
	wraps := make([]bool, 0, total)
	wraps = append(wraps, wrapFlags(st.ScrollbackWraps, nScroll)...)
	wraps = append(wraps, wrapFlags(st.ScreenWraps, nScreen)[:usedRows]...)
	pads := make([]bool, 0, total)
	pads = append(pads, wrapFlags(st.ScrollbackPads, nScroll)...)
	pads = append(pads, wrapFlags(st.ScreenPads, nScreen)[:usedRows]...)
	if len(wraps) > 0 {
		wraps[len(wraps)-1] = false
	}

	keep := min(total, max(st.Height-2, 0))
	split := total - keep
	for i := total - 1; i >= split; i-- {
		var ext int32
		if i < nScroll {
			ext = sbSpans[i].extent
		} else {
			ext = scrSpans[i-nScroll].extent
		}
		if int(ext) > st.Width {
			split = i + 1
			break
		}
	}
	keep = total - split

	packSlice := func(from, to int) []byte {
		n := to - from
		if n <= 0 {
			return nil
		}
		var sbPart, scrPart []byte
		if from < nScroll {
			sbEnd := min(to, nScroll)
			sbPart = st.PackedScrollback[sbSpans[from].start:sbSpans[sbEnd-1].end]
		}
		if to > nScroll {
			scrStart := max(from-nScroll, 0)
			scrEnd := to - nScroll
			scrPart = st.PackedScreen[scrSpans[scrStart].start:scrSpans[scrEnd-1].end]
		}
		buf := make([]byte, 0, binary.MaxVarintLen64+len(sbPart)+len(scrPart))
		buf = binary.AppendUvarint(buf, uint64(n))
		buf = append(buf, sbPart...)
		buf = append(buf, scrPart...)
		return buf
	}

	out := &State{
		Width:              st.Width,
		Height:             st.Height,
		CursorX:            0,
		CursorY:            keep,
		ScrollbackLen:      split,
		Styles:             st.Styles,
		PackedScrollback:   packSlice(0, split),
		PackedScreen:       packSlice(split, total),
		ScrollbackBase:     st.ScrollbackBase,
		ScrollbackNumbered: st.ScrollbackNumbered,
		ScrollbackWraps:    wrapBits(wraps[:split]),
		ScreenWraps:        wrapBits(wraps[split:]),
		ScrollbackPads:     wrapBits(pads[:split]),
		ScreenPads:         wrapBits(pads[split:]),
	}
	return Apply(t, out)
}

func rowExtent(row []CellState) int {
	for i := len(row) - 1; i >= 0; i-- {
		c := &row[i]
		if (c.Content != "" && c.Content != " ") || c.StyleState != (StyleState{}) {
			return i + max(c.Width, 1)
		}
	}
	return 0
}

func blankRow(row []CellState) bool { return rowExtent(row) == 0 }
