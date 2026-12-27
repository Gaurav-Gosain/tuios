// Package termio writes a client's frames to its terminal: the diff of the
// composed cells, the terminal modes and the cursor.
//
// It does the work of Bubble Tea's renderer for a program run with
// tea.WithoutRenderer. That renderer takes the frame as a string and parses it
// back into cells before it diffs them; a Screen diffs the cells the
// compositor already drew. The mode rules (alternate screen, mouse, focus,
// bracketed paste, keyboard enhancements, title, cursor) are the renderer's,
// in its order, so a terminal sees the same sequences.
package termio

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
)

// Screen is one terminal's view of the frames written to it. Its methods run
// on the program's Update goroutine; only the write happens elsewhere.
type Screen struct {
	cf   *cellFrame
	body bytes.Buffer
	out  *writer

	scratch  *cell.Buffer
	w, h     int
	rows     []bool
	diffed   int
	maybe    []bool
	maybeAll bool
	passed   *cell.Buffer

	started, query, syncd bool
	pre                   bytes.Buffer
	staged                *cell.Buffer
	shown                 cell.Buffer
	view                  *tea.View
	framed                bool
	drawn                 func()

	last            *tea.View
	closed          bool
	closing         bool
	keyboardQueries int

	console  *os.File
	restore  func()
	released bool
	lent     bool
	saved    ttymode.Mode
	handed   *Handed

	environ   []string
	profile   colorprofile.Profile
	output    Output
	graphemes bool
	sideways  bool
}

// Output says how the bytes reach the terminal, which decides how the diff
// may move the cursor. Bubble Tea derives both from its input.
type Output struct {
	// Raw: the program's input is a terminal it puts in raw mode, so the
	// output is not post-processed. When it is not a terminal (an SSH
	// channel with no real PTY, the browser build), a newline reaches the
	// terminal as CR LF, and backspace is not trusted to move the cursor.
	Raw bool
	// Console is that terminal: the Screen puts it in raw mode from New,
	// and back while it is released and when it is closed, as Bubble Tea
	// does for its input when it runs a renderer.
	Console *os.File
	// Handed is the terminal as the window before this one left it, nil when
	// this Screen is the first.
	Handed *Handed
}

// New makes the Screen for a terminal reached through out. environ is the
// program's environment: TERM decides which sequences the diff may use, as it
// does for Bubble Tea's renderer.
func New(out io.Writer, environ []string, profile colorprofile.Profile, o Output) *Screen {
	s := &Screen{out: newWriter(out), console: o.Console,
		environ: environ, profile: profile, output: o}
	s.handed, s.saved = o.Handed, ttymode.Get(o.Console)
	s.restore = makeRaw(o.Console)
	if o.Handed != nil && o.Handed.Mode != "" {
		s.saved, s.restore = o.Handed.Mode, s.restoreFirst
	}
	s.cf = newCellFrame(encoderCaps(environ, o, profile))
	s.query = shouldQuerySync(environ)
	return s
}

func shouldQuerySync(environ []string) bool {
	termType, _ := getenv(environ, "TERM")
	termProg, okTermProg := getenv(environ, "TERM_PROGRAM")
	_, okSSHTTY := getenv(environ, "SSH_TTY")
	_, okWT := getenv(environ, "WT_SESSION")
	return (!okTermProg && !okSSHTTY) || okWT ||
		(okTermProg && !strings.Contains(termProg, "Apple") && !okSSHTTY) ||
		strings.Contains(termType, "ghostty") || strings.Contains(termType, "wezterm") ||
		strings.Contains(termType, "alacritty") || strings.Contains(termType, "kitty") ||
		strings.Contains(termType, "rio")
}

// SetColorProfile sets the profile the diff steps colours down to.
func (s *Screen) SetColorProfile(p colorprofile.Profile) {
	if p == s.profile {
		return
	}
	s.profile = p
	s.cf.enc.Caps = encoderCaps(s.environ, s.output, p)
	s.cf.forget()
}

// ModeReport takes the terminal's answers to the start query.
func (s *Screen) ModeReport(msg tea.ModeReportMsg) {
	switch msg.Mode {
	case ansi.ModeSynchronizedOutput:
		if msg.Value == ansi.ModeReset {
			s.syncd = true
		}
	case ansi.ModeUnicodeCore:
		if msg.Value == ansi.ModeReset || msg.Value == ansi.ModeSet || msg.Value == ansi.ModePermanentlySet {
			s.graphemes = true
		}
	}
}

func (s *Screen) start() {
	if s.started {
		return
	}
	s.started = true
	if s.handed != nil {
		s.startHanded(s.handed)
	} else {
		s.pre.WriteString(ansi.SetModeAltScreenSaveCursor)
	}
	if s.query {
		s.pre.WriteString(ansi.RequestModeSynchronizedOutput + ansi.RequestModeUnicodeCore)
	}
	s.cf.enc.Invalidate()
}

// Frame takes a newly composed frame and reports whether it differs from the
// frame last written. Nothing is diffed or written yet: Commit does that, so
// frames composed before the write merge into one, as Bubble Tea's renderer
// wrote only the view it held when its flush came. buf must stay as composed
// until Commit, or be composed again.
func (s *Screen) Frame(buf *cell.Buffer) bool {
	return s.FrameRows(buf, nil)
}

// FrameRows is Frame for a frame that differs from the frame passed last
// only in the rows rows marks: the rest are the cells that frame had. nil
// marks every row, and so does a frame in another buffer than the last.
// Only the marked rows, and those of frames not yet written, are compared
// with the frame shown.
func (s *Screen) FrameRows(buf *cell.Buffer, rows []bool) bool {
	if s.off() {
		return false
	}
	s.staged = buf
	defer func() { s.passed = buf }()
	h := buf.H
	switch {
	case rows == nil || len(rows) != h || len(s.maybe) != h || buf != s.passed:
		s.maybeAll = true
		s.maybe = slices.Grow(s.maybe[:0], h)[:h]
	case !s.maybeAll:
		for y, r := range rows {
			s.maybe[y] = s.maybe[y] || r
		}
	}
	if s.maybeAll || s.shown.W != buf.W || s.shown.H != h || s.shown.Tab != buf.Tab {
		return !sameCells(buf, &s.shown)
	}
	for y, r := range s.maybe {
		if r && !sameRow(buf.Row(y), s.shown.Row(y)) {
			return true
		}
	}
	return false
}

// FrameString is Frame for a frame drawn as a string, w by h cells.
func (s *Screen) FrameString(content string, w, h int) bool {
	w, h = max(w, 1), max(h, 1)
	if s.scratch == nil {
		tab := s.cf.tab
		if tab == nil {
			tab = cell.NewTable()
		}
		s.scratch = cell.NewBuffer(w, h, tab)
	}
	if s.cf.tab != nil {
		s.scratch.Tab = s.cf.tab
	}
	s.scratch.Resize(w, h)
	s.scratch.Clear()
	s.scratch.Parse(0, 0, content, 0)
	return s.Frame(s.scratch)
}

// Flush takes the modes v asks for and the cursor, for the next Commit.
// framed says a frame was composed for it: that write goes out even when
// empty, because the writer behind it may owe graphics to a frame write.
func (s *Screen) Flush(v tea.View, framed bool) {
	if s.off() {
		return
	}
	keep := v
	keep.Content = ""
	s.view = &keep
	s.framed = s.framed || framed
}

// AfterFrame stages a callback with this frame. The writer calls it only
// after writing the frame, or the last frame that supersedes it.
func (s *Screen) AfterFrame(drawn func()) { s.drawn = drawn }

// Commit writes what changed since the last Commit: the modes, the cells of
// the frame staged last, and the cursor. Called once a flush is due (Bubble
// Tea's flush message), so everything composed before it goes out in one
// write.
func (s *Screen) Commit() {
	if s.off() || s.view == nil {
		return
	}
	v := s.view
	if !s.framed && s.staged == nil && s.pre.Len() == 0 && modesEqual(s.last, v) {
		s.view = nil
		return
	}
	s.start()
	if buf := s.staged; buf != nil {
		s.diff(buf)
		s.staged = nil
	}
	last, took := s.last, s.handed
	if took != nil {
		last = staleView(v)
		s.handed = nil
	}
	out, query := s.encode(s.pre.Bytes(), last, v, took != nil)
	if took != nil {
		out = endHanded(out)
	}
	switch {
	case s.out.over(len(out)):
		s.cf.enc.Invalidate()
		out, query = s.encode([]byte(ansi.SetModeAltScreenSaveCursor), staleView(v), v, true)
		s.keyboardQueries -= s.out.enqueue(out, query, true, s.drawn)
	case len(out) > 0 || s.framed:
		s.out.enqueue(out, query, false, s.drawn)
	}
	if query {
		s.keyboardQueries++
	}
	s.pre.Reset()
	s.framed = false
	s.last = v
	s.view = nil
	if took != nil && took.Drawn != nil {
		took.Drawn()
	}
}

func (s *Screen) encode(pre []byte, lv, v *tea.View, force bool) ([]byte, bool) {
	first := lv == nil
	var modes, post bytes.Buffer
	query := writeModes(&modes, lv, v)

	if s.cf.buf != nil {
		var cur cell.Cursor
		if v.Cursor != nil {
			cur = cell.Cursor{X: v.Cursor.X, Y: v.Cursor.Y, Visible: true}
		}
		s.cf.out = s.cf.enc.Encode(s.cf.out[:0], s.cf.buf, cur)
		s.body.Write(s.cf.out)
	}

	didShow := !first && lv.Cursor != nil
	show := v.Cursor != nil
	change := first || force || didShow != show
	around := !s.syncd && s.body.Len() > 0 && show && didShow
	if (change && !show) || around {
		modes.WriteString(ansi.ResetModeTextCursorEnable)
	}
	if (change && show) || around {
		post.WriteString(ansi.SetModeTextCursorEnable)
	}

	out := make([]byte, 0, len(pre)+modes.Len()+s.body.Len()+post.Len())
	out = append(out, pre...)
	out = append(out, modes.Bytes()...)
	out = append(out, s.body.Bytes()...)
	out = append(out, post.Bytes()...)
	s.body.Reset()
	return out, query
}

type staleColor struct{}

func (staleColor) RGBA() (r, g, b, a uint32) { return 0, 0, 0, 0xffff }

func staleView(v *tea.View) *tea.View {
	lv := &tea.View{
		DisableBracketedPasteMode: !v.DisableBracketedPasteMode,
		ReportFocus:               !v.ReportFocus,
		WindowTitle:               v.WindowTitle + " ",
		KeyboardEnhancements:      v.KeyboardEnhancements,
		ForegroundColor:           staleColor{},
		BackgroundColor:           staleColor{},
		Cursor:                    &tea.Cursor{Color: staleColor{}},
	}
	lv.KeyboardEnhancements.ReportEventTypes = !v.KeyboardEnhancements.ReportEventTypes
	if v.MouseMode == tea.MouseModeAllMotion {
		lv.MouseMode = tea.MouseModeCellMotion
	} else {
		lv.MouseMode = tea.MouseModeAllMotion
	}
	if v.Cursor != nil {
		lv.Cursor.Shape = (v.Cursor.Shape + 1) % 3
		lv.Cursor.Blink = v.Cursor.Blink
	}
	return lv
}

// Sync writes the frames Commit queued now, on the caller's goroutine, and
// returns once they are written. A test's settle probe needs it: its answer
// counts the bytes written to the terminal, and a frame still in the queue
// would not be in that count.
func (s *Screen) Sync() {
	if s.off() {
		return
	}
	s.out.flush()
}

// Resized tells the Screen that the terminal changed size. A terminal moves
// or cuts what it shows when it resizes, even when it comes back to the size
// of the frame shown, so the next Commit draws every cell again.
func (s *Screen) Resized() {
	if s.off() {
		return
	}
	s.shown = cell.Buffer{}
	s.cf.enc.Invalidate()
}

// Sideways says whether the frames staged from now on move sideways, as a
// workspace slide does. No row of such a frame moved up or down, so the diff
// skips the scroll optimizer, which hashes every row to look for one.
func (s *Screen) Sideways(v bool) { s.sideways = v }

func (s *Screen) diff(buf *cell.Buffer) {
	w, h := buf.W, buf.H
	s.cf.use(buf.Tab)
	stale := s.cf.stale()
	full := stale || s.shown.W != w || s.shown.H != h || s.shown.Tab != buf.Tab
	s.w, s.h = w, h
	s.cf.size(w, h)
	if len(s.rows) != h {
		s.rows = make([]bool, h)
	}
	changed := 0
	all := full || s.maybeAll || len(s.maybe) != h
	for y := range h {
		s.rows[y] = full || ((all || s.maybe[y]) && !sameRow(buf.Row(y), s.shown.Row(y)))
		if s.rows[y] {
			changed++
		}
	}
	s.maybeAll = false
	clear(s.maybe)
	s.diffed = changed
	if changed == 0 {
		return
	}
	if s.sideways {
		s.cf.enc.Caps &^= cell.CapScroll
	} else {
		s.cf.enc.Caps = encoderCaps(s.environ, s.output, s.profile)
	}
	for y, c := range s.rows {
		if c {
			s.cf.row(y, buf.Row(y), s.profile)
		}
	}
	if full {
		copyCells(&s.shown, buf)
		return
	}
	for y, c := range s.rows {
		if c {
			copy(s.shown.Row(y), buf.Row(y))
		}
	}
}

// ForgetFrame drops the Screen's pointers to the buffer of the frame passed
// last, so a caller that frees that buffer gives its memory back. It reports
// false, and keeps them, while that frame waits for Commit. The next frame is
// then compared in full with the frame shown, as a frame in a new buffer is.
func (s *Screen) ForgetFrame() bool {
	if s.staged != nil {
		return false
	}
	s.passed = nil
	return true
}

// DiffedRows is how many rows the last diff found changed and passed to the
// terminal renderer, for the frame cost benchmarks and budgets.
func (s *Screen) DiffedRows() int { return s.diffed }

func sameCells(a, b *cell.Buffer) bool {
	if a.W != b.W || a.H != b.H || a.Tab != b.Tab {
		return false
	}
	return sameRow(a.Cells, b.Cells)
}

func copyCells(dst, src *cell.Buffer) {
	if dst.W != src.W || dst.H != src.H || len(dst.Cells) != len(src.Cells) {
		dst.Cells = make([]cell.Cell, len(src.Cells))
		dst.Dirty = make([]uint64, (src.H+63)/64)
	}
	dst.W, dst.H, dst.Tab = src.W, src.H, src.Tab
	copy(dst.Cells, src.Cells)
}

// KeyboardReply accounts for one decoded reply to a keyboard query.
func (s *Screen) KeyboardReply() {
	if s.keyboardQueries > 0 {
		s.keyboardQueries--
	}
}

// KeyboardPending reports whether the terminal owes a keyboard report.
func (s *Screen) KeyboardPending() bool { return s.keyboardQueries > 0 }

// FinishKeyboard restores the keyboard before the input loop ends. It
// leaves the pane visible until Close and reports whether a reply is due.
func (s *Screen) FinishKeyboard() bool {
	if s.off() || s.last == nil {
		return false
	}
	s.closing = true
	s.out.flush()
	s.out.writeNow([]byte(ansi.ResetModifyOtherKeys + ansi.PopKittyKeyboard(1)))
	return s.keyboardQueries > 0
}

// Close puts the terminal back the way Bubble Tea's renderer does when an
// alternate screen program ends, after the queued frames are written. The
// Screen draws nothing after it.
func (s *Screen) Close() {
	if s.closed {
		return
	}
	s.closed = true
	s.out.stop()
	if !s.released && (s.last != nil || s.handed == nil) {
		s.out.writeNow(s.leave())
		s.restore()
	}
}

// Release hands the terminal to another program (an editor, or the shell
// on a suspend): the queued frames go out, the modes are put back, the
// alternate screen is left and the console leaves raw mode.
func (s *Screen) Release() {
	if s.off() || !s.started {
		return
	}
	s.released = true
	s.out.flush()
	s.out.writeNow(s.leave())
	s.restore()
}

// Restore takes the terminal back after Release. The next frame enters the
// alternate screen again, writes every mode and redraws every cell.
func (s *Screen) Restore() {
	if s.closed || !s.released {
		return
	}
	s.released = false
	s.restore = makeRaw(s.console)
	s.last = nil
	s.forget()
}

func (s *Screen) forget() {
	s.keyboardQueries = 0
	s.started = false
	s.w, s.h = 0, 0
	s.shown = cell.Buffer{}
	s.staged, s.view = nil, nil
	s.cf = newCellFrame(encoderCaps(s.environ, s.output, s.profile))
}

func (s *Screen) off() bool { return s.closed || s.released || s.lent || s.closing }

func (s *Screen) leave() []byte {
	lv := s.last
	if lv == nil {
		return nil
	}
	var b bytes.Buffer
	if !s.closing {
		b.WriteString(ansi.ResetModifyOtherKeys + ansi.PopKittyKeyboard(1))
	}
	b.WriteString(ansi.CursorPosition(1, max(s.h, 1)))
	b.WriteString(ansi.ResetModeAltScreenSaveCursor)
	if lv.Cursor == nil {
		b.WriteString(ansi.SetModeTextCursorEnable)
	}
	if !lv.DisableBracketedPasteMode {
		b.WriteString(ansi.ResetModeBracketedPaste)
	}
	if lv.ReportFocus {
		b.WriteString(ansi.ResetModeFocusEvent)
	}
	if lv.MouseMode != tea.MouseModeNone {
		b.WriteString(ansi.ResetModeMouseButtonEvent + ansi.ResetModeMouseAnyEvent + ansi.ResetModeMouseExtSgr)
	}
	if lv.WindowTitle != "" {
		b.WriteString(ansi.SetWindowTitle(""))
	}
	if cursorStyle(lv.Cursor) != 0 {
		b.WriteString(ansi.SetCursorStyle(0))
	}
	if lv.Cursor != nil && lv.Cursor.Color != nil {
		b.WriteString(ansi.ResetCursorColor)
	}
	return b.Bytes()
}

func writeModes(b *bytes.Buffer, lv, v *tea.View) bool {
	first := lv == nil
	if first || v.DisableBracketedPasteMode != lv.DisableBracketedPasteMode {
		if !v.DisableBracketedPasteMode {
			b.WriteString(ansi.SetModeBracketedPaste)
		} else if !first {
			b.WriteString(ansi.ResetModeBracketedPaste)
		}
	}
	if first || v.ReportFocus != lv.ReportFocus {
		if v.ReportFocus {
			b.WriteString(ansi.SetModeFocusEvent)
		} else if !first {
			b.WriteString(ansi.ResetModeFocusEvent)
		}
	}
	if first || v.MouseMode != lv.MouseMode {
		switch v.MouseMode {
		case tea.MouseModeNone:
			if !first && lv.MouseMode != tea.MouseModeNone {
				b.WriteString(ansi.ResetModeMouseButtonEvent + ansi.ResetModeMouseAnyEvent + ansi.ResetModeMouseExtSgr)
			}
		case tea.MouseModeCellMotion:
			if !first && lv.MouseMode == tea.MouseModeAllMotion {
				b.WriteString(ansi.ResetModeMouseAnyEvent)
			}
			b.WriteString(ansi.SetModeMouseButtonEvent + ansi.SetModeMouseExtSgr)
		case tea.MouseModeAllMotion:
			if !first && lv.MouseMode == tea.MouseModeCellMotion {
				b.WriteString(ansi.ResetModeMouseButtonEvent)
			}
			b.WriteString(ansi.SetModeMouseAnyEvent + ansi.SetModeMouseExtSgr)
		}
	}
	if (first && v.WindowTitle != "") || (!first && v.WindowTitle != lv.WindowTitle) {
		b.WriteString(ansi.SetWindowTitle(v.WindowTitle))
	}
	query := first || v.KeyboardEnhancements != lv.KeyboardEnhancements
	if query {
		b.WriteString(ansi.SetModifyOtherKeys2)
		flags := keyboardFlags(v.KeyboardEnhancements)
		if first {
			b.WriteString(ansi.PushKittyKeyboard(flags))
		} else {
			b.WriteString(ansi.KittyKeyboard(flags, 1))
		}
		b.WriteString(ansi.RequestKittyKeyboard)
	}

	var cc, lcc, lfg, lbg color.Color
	var lcur *tea.Cursor
	if v.Cursor != nil {
		cc = v.Cursor.Color
	}
	if !first {
		lcur = lv.Cursor
		if lcur != nil {
			lcc = lcur.Color
		}
		lfg, lbg = lv.ForegroundColor, lv.BackgroundColor
	}
	for _, c := range []struct {
		now, was color.Color
		reset    string
		set      func(string) string
	}{
		{cc, lcc, ansi.ResetCursorColor, ansi.SetCursorColor},
		{v.ForegroundColor, lfg, ansi.ResetForegroundColor, ansi.SetForegroundColor},
		{v.BackgroundColor, lbg, ansi.ResetBackgroundColor, ansi.SetBackgroundColor},
	} {
		if c.now == c.was {
			continue
		}
		if c.now == nil {
			b.WriteString(c.reset)
			continue
		}
		r, g, bl, _ := c.now.RGBA()
		b.WriteString(c.set(fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, bl>>8)))
	}
	if cs := cursorStyle(v.Cursor); cs != cursorStyle(lcur) {
		b.WriteString(ansi.SetCursorStyle(cs))
	}
	return query
}

func keyboardFlags(ke tea.KeyboardEnhancements) int {
	flags := 1
	if ke.ReportEventTypes {
		flags |= ansi.KittyReportEventTypes
	}
	if ke.ReportAlternateKeys {
		flags |= ansi.KittyReportAlternateKeys
	}
	if ke.ReportAllKeysAsEscapeCodes {
		flags |= ansi.KittyReportAllKeysAsEscapeCodes
	}
	if ke.ReportAssociatedText {
		flags |= ansi.KittyReportAssociatedKeys
	}
	return flags
}

func cursorStyle(cur *tea.Cursor) int {
	if cur == nil {
		return 0
	}
	style := int(cur.Shape)*2 + 1
	if !cur.Blink {
		style++
	}
	return style
}

func modesEqual(a, b *tea.View) bool {
	if a == nil || b == nil {
		return false
	}
	if (a.Cursor == nil) != (b.Cursor == nil) || (a.Cursor != nil && *a.Cursor != *b.Cursor) {
		return false
	}
	return a.AltScreen == b.AltScreen && a.MouseMode == b.MouseMode && a.ReportFocus == b.ReportFocus &&
		a.DisableBracketedPasteMode == b.DisableBracketedPasteMode &&
		a.KeyboardEnhancements == b.KeyboardEnhancements && a.WindowTitle == b.WindowTitle &&
		a.ForegroundColor == b.ForegroundColor && a.BackgroundColor == b.BackgroundColor
}

// Print writes s to the terminal after Close: what a program leaves on the
// screen when it ends.
func (s *Screen) Print(str string) {
	if s.closed {
		s.out.writeNow([]byte(str))
	}
}

// Shown is the frame the terminal shows: the cells last written, nil before
// the first. The caller must not change it.
func (s *Screen) Shown() *cell.Buffer {
	if s.shown.W == 0 {
		return nil
	}
	return &s.shown
}
