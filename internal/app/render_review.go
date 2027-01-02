package app

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"github.com/charmbracelet/x/ansi"
)

const (
	reviewMinW = 48
	reviewMinH = 10
)

const (
	reviewListMin   = 16
	reviewListShare = 35
)

type reviewRowKind int

const (
	reviewRowInfo reviewRowKind = iota
	reviewRowHunk
	reviewRowLine
	reviewRowNote
	reviewRowEditor
	reviewRowReverted
)

type reviewRow struct {
	kind              reviewRowKind
	hunk, line, other int
	note              int
	text              string
	first             bool
}

type reviewSeg struct {
	fg   color.Color
	text string
	bold bool
}

func reviewPaint(segs []reviewSeg, width int, bg color.Color) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for _, sg := range segs {
		if sg.text == "" {
			continue
		}
		w := ansi.StringWidth(sg.text)
		if used+w > width {
			ell := chromekit.Ellipsis()
			room := width - used
			text := ansi.Truncate(sg.text, room, ell)
			if ansi.StringWidth(ell) >= room {
				text = ansi.Truncate(sg.text, room, "")
			}
			b.WriteString(spanSGR(sg.fg, bg, sg.bold, text))
			used += ansi.StringWidth(text)
			break
		}
		b.WriteString(spanSGR(sg.fg, bg, sg.bold, sg.text))
		used += w
	}
	if used < width {
		b.WriteString(spanSGR(nil, bg, false, strings.Repeat(" ", width-used)))
	}
	return b.String()
}

func spanSGR(fg, bg color.Color, bold bool, text string) string {
	if strings.ContainsAny(text, "\t\r\n") {
		s := lipgloss.NewStyle().Foreground(fg).Bold(bold)
		if bg != nil {
			s = s.Background(bg)
		}
		return s.Render(text)
	}
	var st ansi.Style
	if bold {
		st = st.Bold()
	}
	if fg != nil && fg != (lipgloss.NoColor{}) {
		st = st.ForegroundColor(fg)
	}
	if bg != nil && bg != (lipgloss.NoColor{}) {
		st = st.BackgroundColor(bg)
	}
	return st.Styled(text)
}

func reviewSpaces(n int, bg color.Color) string {
	if n <= 0 {
		return ""
	}
	return overlay.PlainText(bg, strings.Repeat(" ", n))
}

func reviewInk(text string, fg, bg color.Color) string {
	return overlay.Text(bg, fg, text)
}

func reviewText(s string) string {
	tabs := 0
	nonASCII := false
	for i := range len(s) {
		b := s[i]
		if b >= 0x20 && b <= 0x7e {
			continue
		}
		if b == '\t' {
			tabs++
			continue
		}
		nonASCII = true
		break
	}
	if !nonASCII {
		if tabs == 0 {
			return s
		}
		var b strings.Builder
		b.Grow(len(s) + tabs*3)
		start := 0
		for i := range len(s) {
			if s[i] == '\t' {
				b.WriteString(s[start:i])
				b.WriteString("    ")
				start = i + 1
			}
		}
		b.WriteString(s[start:])
		return b.String()
	}
	ascii := chromekit.UseASCII()
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\t' {
			b.WriteString("    ")
			continue
		}
		if printableRune(r, ascii) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func reviewBar() string {
	if chromekit.UseASCII() {
		return ">"
	}
	return "▌"
}

func (m *OS) reviewLayout() (w, h, listW, diffW, paneH int) {
	w, h = m.GetRenderWidth(), m.GetRenderHeight()
	inner := w - 2
	widest := 0
	for _, e := range m.review.files {
		if n := len(e.path) + 4 + reviewFileCountsLen(m.review, e); n > widest {
			widest = n
		}
	}
	listW = min(max(widest, reviewListMin), inner*reviewListShare/100)
	if lw := m.review.listWidth; lw > 0 {
		listW = min(max(lw, reviewListMin), max(inner-5-reviewDiffMin, reviewListMin))
	}
	diffW = inner - listW - 5
	paneH = h - 6
	return
}

func (m *OS) reviewRowsWidth() int {
	_, _, _, diffW, _ := m.reviewLayout()
	return max(diffW, 1)
}

func reviewFileCounts(r reviewState, e reviewFileEntry) string {
	if e.file == nil {
		n := 0
		for _, note := range r.notes {
			if note.Path == e.path {
				n++
			}
		}
		return reviewCount(n, "note")
	}
	if e.file.Skipped {
		return "not read"
	}
	if e.file.Binary {
		return "binary"
	}
	return "+" + strconv.Itoa(e.file.Added) + " -" + strconv.Itoa(e.file.Removed)
}

func intDigits(n int) int {
	if n == 0 {
		return 1
	}
	d := 0
	if n < 0 {
		d = 1
		n = -n
	}
	for n > 0 {
		d++
		n /= 10
	}
	return d
}

func reviewFileCountsLen(r reviewState, e reviewFileEntry) int {
	if e.file == nil {
		return len(reviewFileCounts(r, e))
	}
	if e.file.Skipped {
		return len("not read")
	}
	if e.file.Binary {
		return len("binary")
	}
	return 3 + intDigits(e.file.Added) + intDigits(e.file.Removed)
}

func reviewAuthor(by string) string {
	switch {
	case by == "shell":
		return "a script"
	case strings.HasPrefix(by, "link:"):
		return reviewText(strings.TrimPrefix(by, "link:"))
	default:
		return "pane " + shortWindowLabel(reviewText(by))
	}
}

func reviewNoteLines(n review.Note, to string, placed bool, width int, now time.Time) []string {
	label := "note"
	switch {
	case n.Outdated:
		label = "outdated note, line " + strconv.Itoa(n.Line)
		if n.Quote != "" {
			label += " `" + reviewText(n.Quote) + "`"
		}
	case n.IsHunk():
		label = "note (hunk)"
		if !placed {
			label += " " + reviewText(n.HunkHeader)
		}
	case !placed:
		label = "note, line " + strconv.Itoa(n.Line)
	}
	if n.By != "" && n.By != "human" {
		label += " from " + reviewAuthor(n.By)
	}
	label += to
	text := label + ": " + reviewText(strings.ReplaceAll(n.Text, "\n", " "))
	if n.SentAt > 0 {
		text += "  sent " + units.Waited(n.SentAt, now)
	}
	width = max(width, 8)
	return strings.Split(ansi.Wrap(text, width, ""), "\n")
}

func reviewNumW(f *review.File) int {
	numW := 3
	if f == nil {
		return numW
	}
	for _, hk := range f.Hunks {
		numW = max(numW, len(strconv.Itoa(hk.OldStart+hk.OldLines)), len(strconv.Itoa(hk.NewStart+hk.NewLines)))
	}
	return numW
}

const reviewSplitMinCode = 24

func reviewSplitFits(f *review.File, width int) bool {
	if f == nil || len(f.Hunks) == 0 || f.Paged {
		return false
	}
	return width >= 2+2*(reviewNumW(f)+1+diffview.SignWidth+reviewSplitMinCode)
}

func (m *OS) reviewSplitOn(width int) bool {
	e := m.review.currentFile()
	return m.review.split && e != nil && reviewSplitFits(e.file, width)
}

func reviewNoteIndent(f *review.File, split bool) int {
	if f == nil || len(f.Hunks) == 0 {
		return 1
	}
	if split {
		return 1 + reviewNumW(f) + 1
	}
	return 1 + 2*(reviewNumW(f)+1)
}

func (m *OS) reviewRows(width int) []reviewRow {
	r := &m.review
	e := r.currentFile()
	if e == nil {
		return nil
	}
	r.reviewPagedLines(e.file)
	now := time.Now()
	split := m.reviewSplitOn(width)
	noteW := width - reviewNoteIndent(e.file, split) - 2
	ed := r.editor
	if ed != nil && ed.kind != reviewEditNote {
		ed = nil
	}

	type key struct{ hunk, line int }
	atLine := map[key][]int{}
	atHunk := map[int][]int{}
	var loose []int
	for _, i := range r.notesOn(e.path) {
		n := r.notes[i]
		h, l := -1, -1
		if !n.Outdated && e.file != nil {
			h, l = reviewPlace(e.file, n)
		}
		switch {
		case h < 0:
			loose = append(loose, i)
		case l < 0:
			atHunk[h] = append(atHunk[h], i)
		default:
			atLine[key{h, l}] = append(atLine[key{h, l}], i)
		}
	}

	reverted := r.reviewLastRevert(e.path)
	var shape []int
	if ed == nil && reverted == nil && len(atLine)+len(atHunk)+len(loose) == 0 {
		shape = r.reviewShape(e)
		if len(shape) > 0 && r.plainFile == e.file && r.plainSplit == split && (!split || r.hunks != nil) && slices.Equal(shape, r.plainShape) {
			return r.plainRows
		}
	}

	size := 1 + 2*len(atLine) + 2*len(atHunk) + 2*len(loose)
	if e.file != nil {
		for _, hunk := range e.file.Hunks {
			size += 1 + len(hunk.Lines)
		}
	}
	rows := make([]reviewRow, 0, size)
	addNote := func(i, hunk int, placed bool) {
		n := r.notes[i]
		if ed != nil && ed.noteID == n.ID {
			rows = append(rows, reviewRow{kind: reviewRowEditor, hunk: hunk, line: -1, other: -1, note: i})
			return
		}
		for j, text := range reviewNoteLines(n, m.reviewNoteTo(n), placed, noteW, now) {
			rows = append(rows, reviewRow{kind: reviewRowNote, hunk: hunk, line: -1, other: -1, note: i, text: text, first: j == 0})
		}
	}
	info := func(text string) {
		rows = append(rows, reviewRow{kind: reviewRowInfo, hunk: -1, line: -1, other: -1, note: -1, text: text})
	}
	switch {
	case e.file == nil:
		info("No longer changed. Its notes are kept until you resolve them with x.")
	case e.file.Skipped:
		info("Not read: " + reviewText(e.file.WhySkipped()) + ".")
	case e.file.Binary:
		info("Binary file, " + reviewFileCounts(*r, *e) + ". No text is shown.")
	case e.file.Truncated:
		info("Too large to show here: " + reviewFileCounts(*r, *e) + " lines. tuios review --json reads it.")
	case len(e.file.Hunks) == 0:
		info("No lines changed (" + reviewStatusWord(e.file.Status) + ").")
	}
	for _, i := range loose {
		addNote(i, -1, false)
	}
	if e.file == nil {
		return rows
	}
	line := func(h, l, other int) {
		rows = append(rows, reviewRow{kind: reviewRowLine, hunk: h, line: l, other: other, note: -1})
		for _, at := range []int{other, l} {
			if at < 0 {
				continue
			}
			for _, i := range atLine[key{h, at}] {
				addNote(i, h, true)
			}
		}
		if ed != nil && ed.noteID == "" && ed.hunk == "" && ed.hunkIdx == h && (ed.lineIdx == l || other >= 0 && ed.lineIdx == other) {
			rows = append(rows, reviewRow{kind: reviewRowEditor, hunk: h, line: ed.lineIdx, other: -1, note: -1})
		}
	}
	for h, hunk := range e.file.Hunks {
		if reverted != nil && hunk.NewStart > reverted.line {
			rows = append(rows, reviewRow{kind: reviewRowReverted, hunk: -1, line: -1, other: -1, note: -1, text: m.reviewRevertedWords(reverted)})
			reverted = nil
		}
		if !r.reviewHunkShown(hunk) {
			continue
		}
		rows = append(rows, reviewRow{kind: reviewRowHunk, hunk: h, line: -1, other: -1, note: -1})
		switch {
		case r.reviewFolded(e.path, hunk.Header):
		case split:
			for _, p := range r.reviewHunk(e.file, h, -1).pairs {
				switch {
				case p.Right < 0:
					line(h, p.Left, -1)
				case p.Left >= 0 && p.Left != p.Right:
					line(h, p.Right, p.Left)
				default:
					line(h, p.Right, -1)
				}
			}
		default:
			for l := range hunk.Lines {
				line(h, l, -1)
			}
		}
		for _, i := range atHunk[h] {
			addNote(i, h, true)
		}
		if ed != nil && ed.noteID == "" && ed.hunk != "" && ed.hunkIdx == h {
			rows = append(rows, reviewRow{kind: reviewRowEditor, hunk: h, line: -1, other: -1, note: -1})
		}
	}
	if reverted != nil {
		rows = append(rows, reviewRow{kind: reviewRowReverted, hunk: -1, line: -1, other: -1, note: -1, text: m.reviewRevertedWords(reverted)})
	}
	if len(shape) > 0 {
		r.plainShape, r.plainRows, r.plainFile, r.plainSplit = shape, rows, e.file, split
	}
	return rows
}

func (r *reviewState) reviewShape(e *reviewFileEntry) []int {
	f := e.file
	if f == nil || f.Skipped || f.Binary || f.Truncated {
		return nil
	}
	shape := make([]int, len(f.Hunks))
	for h, hunk := range f.Hunks {
		switch {
		case !r.reviewHunkShown(hunk):
			shape[h] = -2
		case r.reviewFolded(e.path, hunk.Header):
			shape[h] = -1
		default:
			shape[h] = len(hunk.Lines)
		}
	}
	return shape
}

func reviewStatusWord(status string) string {
	switch status {
	case review.StatusAdded:
		return "added"
	case review.StatusDeleted:
		return "deleted"
	case review.StatusRenamed:
		return "renamed"
	case review.StatusUntracked:
		return "new, not added to git"
	}
	return "modified"
}

func reviewPlace(f *review.File, n review.Note) (hunk, line int) {
	if n.IsHunk() {
		for h, hk := range f.Hunks {
			if hk.Header == n.HunkHeader {
				return h, -1
			}
		}
		for h, hk := range f.Hunks {
			start, count := hk.NewStart, hk.NewLines
			if n.Side == review.SideOld {
				start, count = hk.OldStart, hk.OldLines
			}
			if n.Line >= start && n.Line < start+max(count, 1) {
				return h, -1
			}
		}
		return -1, -1
	}
	for h, hk := range f.Hunks {
		for l, ln := range hk.Lines {
			if n.Side == review.SideOld {
				if ln.Op != review.OpAdd && ln.Old == n.Line {
					return h, l
				}
			} else if ln.Op != review.OpDelete && ln.New == n.Line {
				return h, l
			}
		}
	}
	return -1, -1
}

func reviewFrame(w, h int, title string, body []string, border, bg color.Color) string {
	tl, tr, bl, br, hz, vt := "╭", "╮", "╰", "╯", "─", "│"
	lj, rj := "├", "┤"
	if chromekit.UseASCII() {
		tl, tr, bl, br, hz, vt = "+", "+", "+", "+", "-", "|"
		lj, rj = "+", "+"
	}
	inner := w - 2
	rulePlain := strings.Repeat(hz, inner)
	top := rulePlain
	if title != "" {
		t := " " + ansi.Truncate(title, max(inner-3, 0), "") + " "
		top = t + strings.Repeat(hz, max(inner-ansi.StringWidth(t), 0))
		top = overlay.Text(bg, border, tl) + overlay.BoldText(bg, border, true, ansi.Truncate(top, inner, "")) + overlay.Text(bg, border, tr)
	} else {
		top = overlay.Text(bg, border, tl+top+tr)
	}
	lines := make([]string, 0, h)
	lines = append(lines, top)
	blank := reviewSpaces(inner, bg)
	leftPipe := overlay.Text(bg, border, vt)
	rightPipe := leftPipe
	leftJoin := overlay.Text(bg, border, lj)
	rightJoin := overlay.Text(bg, border, rj)
	for i := 0; i < h-2; i++ {
		row := blank
		if i < len(body) {
			row = body[i]
		}
		l, r := leftPipe, rightPipe
		if inner > 0 && isReviewRuleRow(row, hz, inner, rulePlain) {
			l, r = leftJoin, rightJoin
		}
		lines = append(lines, l+row+r)
	}
	lines = append(lines, overlay.Text(bg, border, bl+rulePlain+br))
	return strings.Join(lines, "\n")
}

func isReviewRuleRow(row, hz string, inner int, rulePlain string) bool {
	hzLen := len(hz)
	matched := 0
	for i := 0; i < len(row); {
		if row[i] == 0x1b {
			if i+1 >= len(row) || row[i+1] != '[' {
				return ansi.Strip(row) == rulePlain
			}
			i += 2
			for i < len(row) && (row[i] < 0x40 || row[i] > 0x7e) {
				i++
			}
			if i < len(row) {
				i++
			}
			continue
		}
		if i+hzLen > len(row) || row[i:i+hzLen] != hz {
			return false
		}
		i += hzLen
		matched++
		if matched > inner {
			return false
		}
	}
	return matched == inner
}

func reviewHintParts(hints []overlay.Hint, pal *chromekit.Palette) []string {
	parts := make([]string, 0, len(hints))
	for _, h := range hints {
		k := h.Key
		if k == overlay.EnterGlyph {
			k = overlay.EnterKey()
		}
		parts = append(parts, overlay.BoldText(pal.Surface, pal.AccentBright, true, k)+overlay.Text(pal.Surface, pal.FgDim, " "+h.Label))
	}
	return parts
}

func reviewHintStrip(hints []overlay.Hint, pal *chromekit.Palette) string {
	return strings.Join(reviewHintParts(hints, pal), reviewSpaces(2, pal.Surface))
}

func reviewHintsSpans(hints []overlay.Hint, width int, pal *chromekit.Palette) (string, []reviewHintSpan) {
	if len(hints) == 0 {
		return reviewSpaces(width, pal.Surface), nil
	}
	parts := reviewHintParts(hints, pal)
	n := len(parts) - 1
	room := width - 2 - ansi.StringWidth(parts[n])
	used := 0
	keep := make([]string, 0, len(parts))
	var spans []reviewHintSpan
	at := 1
	for i, p := range parts[:n] {
		w := ansi.StringWidth(p)
		next := w
		if len(keep) > 0 {
			next = used + 2 + w
		}
		if next+2 > room {
			continue
		}
		used = next
		keep = append(keep, p)
		spans = append(spans, reviewHintSpan{x0: at, x1: at + w, key: reviewHintKey(hints[i])})
		at += w + 2
	}
	keep = append(keep, parts[n])
	spans = append(spans, reviewHintSpan{x0: at, x1: at + ansi.StringWidth(parts[n]), key: reviewHintKey(hints[n])})
	strip := reviewSpaces(1, pal.Surface) + strings.Join(keep, reviewSpaces(2, pal.Surface))
	return strip + reviewSpaces(width-ansi.StringWidth(strip), pal.Surface), spans
}

func reviewFoldOpen() string {
	if chromekit.UseASCII() {
		return "v"
	}
	return "▾"
}

func reviewFoldShut() string {
	if chromekit.UseASCII() {
		return ">"
	}
	return "▸"
}

func (m *OS) reviewFooterHints(hints []overlay.Hint, width int, pal *chromekit.Palette) string {
	s, spans := reviewHintsSpans(hints, width, pal)
	m.reviewRecordHints(spans, 1)
	return s
}

func (m *OS) reviewRecordHints(spans []reviewHintSpan, x int) {
	r := &m.review
	r.hintHits = r.hintHits[:0]
	for _, s := range spans {
		r.hintHits = append(r.hintHits, reviewHintSpan{x0: s.x0 + x, x1: s.x1 + x, key: s.key})
	}
	r.hintRow = m.GetRenderHeight() - 2
}

func (m *OS) renderReview() string {
	r := &m.review
	if !r.open {
		return ""
	}
	r.hintHits, r.bar = r.hintHits[:0], reviewScrollBar{}
	look := m.reviewLook()
	pal := look.pal
	w, h, listW, diffW, paneH := m.reviewLayout()
	if w < reviewMinW || h < reviewMinH || diffW < 20 {
		msg := "The screen is too small for the review. esc closes it."
		body := []string{reviewPaint([]reviewSeg{{pal.FgDim, " " + msg, false}}, max(w-2, 0), pal.Surface)}
		return reviewFrame(max(w, 4), max(h, 3), "", body, pal.Accent, pal.Surface)
	}
	if m.ReviewCompareShown() {
		return m.renderReviewCompare(w, h, pal)
	}
	inner := w - 2
	rule := reviewInk(strings.Repeat(hzGlyph(), inner), pal.FgMute, pal.Surface)
	body := make([]string, 0, h-2)
	body = append(body, reviewPaint(m.reviewHeader(pal, inner), inner, pal.Surface), rule)

	listLines := m.reviewListLines(listW, paneH, pal)
	defer func() { r.frameRows, r.frameRowsSet = nil, false }()
	diffLines := m.reviewDiffLines(diffW, paneH, look)
	bar := m.reviewBarCells(w-2, len(r.frameRows), paneH, pal)
	sp := reviewSpaces(1, pal.Surface)
	sep := sp + reviewInk(vtGlyph(), pal.FgMute, pal.Surface) + sp
	for i := range paneH {
		body = append(body, sp+listLines[i]+sep+diffLines[i]+bar[i])
	}
	body = append(body, m.reviewStatusRule(inner, pal), m.reviewFooter(inner, pal))
	return reviewFrame(w, h, "", body, pal.Accent, pal.Surface)
}

func (m *OS) reviewStatusRule(width int, pal *chromekit.Palette) string {
	if ed := m.review.editor; ed != nil && ed.saveErr != "" {
		return reviewPaint([]reviewSeg{{pal.Warn, " " + reviewText(ed.saveErr), false}}, width, pal.Surface)
	}
	for i := len(m.Notifications) - 1; i >= 0 && m.review.statusID != ""; i-- {
		last := m.Notifications[i]
		if last.ID == m.review.statusID && !last.StartTime.Before(m.review.openedAt) && last.Message != "" {
			fg := pal.FgDim
			switch last.Type {
			case "error":
				fg = pal.Warn
			case "warning", "warn":
				fg = pal.Warning
			}
			return reviewPaint([]reviewSeg{{fg, " " + reviewText(last.Message), false}}, width, pal.Surface)
		}
	}
	if m.reviewUnsureUnderCursor() {
		return reviewPaint([]reviewSeg{{pal.FgDim, " " + reviewUnsureHint, false}}, width, pal.Surface)
	}
	return reviewInk(strings.Repeat(hzGlyph(), width), pal.FgMute, pal.Surface)
}

func hzGlyph() string {
	if chromekit.UseASCII() {
		return "-"
	}
	return "─"
}

func vtGlyph() string {
	if chromekit.UseASCII() {
		return "|"
	}
	return "│"
}

func (m *OS) reviewHeader(pal *chromekit.Palette, width int) []reviewSeg {
	r := &m.review
	d := r.diff
	name, pane := r.who, ""
	if d != nil && d.Session != "" {
		name = d.Session
		if who := printableTitle(r.who); who != "" && who != d.Session {
			pane = who
		}
	}
	segs := []reviewSeg{{pal.AccentBright, " Review", true}, {pal.Fg, "  " + reviewText(name), true}}
	dim := func(s string) { segs = append(segs, reviewSeg{pal.FgDim, "  " + s, false}) }
	if pane != "" {
		dim(reviewText(pane))
	}
	switch {
	case d == nil && r.loadErr != "":
		dim(r.loadErr)
		return segs
	case d == nil:
		dim("reading the changes")
		return segs
	}
	if r.reviewFiltered() {
		dim(strconv.Itoa(len(r.files)) + " of " + reviewCount(d.Totals.Files, "file"))
	} else {
		dim(reviewCount(d.Totals.Files, "file"))
	}
	segs = append(segs, reviewSeg{pal.Success, "  +" + strconv.Itoa(d.Totals.Added), false}, reviewSeg{pal.Warn, " -" + strconv.Itoa(d.Totals.Removed), false})
	switch {
	case d.Against != "":
		dim("against " + reviewText(d.Against))
	case d.Uncommitted:
		dim("uncommitted only")
	default:
		dim("vs " + reviewText(d.Base))
	}
	if d.Against == "" {
		dim(reviewCount(len(r.notes), "note"))
	}
	if d.Truncated {
		dim("cut at the limits")
	}
	if r.loading && overlay.ShowLoading(r.loadingSince, time.Now()) {
		dim("reading")
	}
	switch {
	case r.live.on:
		segs = append(segs, reviewSeg{pal.Success, "  " + reviewLiveDot(true) + " live", true})
	case r.live.off || d.Against != "":
		dim(reviewLiveDot(false) + " not live")
	}
	if pane != "" && strings.HasSuffix(name, "-"+pane) {
		used := 0
		for _, seg := range segs {
			used += ansi.StringWidth(seg.text)
		}
		if used > width {
			segs = append(segs[:2], segs[3:]...)
		}
	}
	r.follow.x0, r.follow.x1 = 0, 0
	if who := r.reviewFollowing(); who != "" {
		segs = append(segs, reviewSeg{pal.FgDim, "  following ", false}, reviewSeg{pal.Fg, who, true})
	} else if n := r.reviewFreshCount(); n > 0 {
		at := 1
		for _, s := range segs {
			at += ansi.StringWidth(s.text)
		}
		words := reviewFreshWords(n)
		r.follow.x0, r.follow.x1 = at+2, at+2+ansi.StringWidth(words)
		segs = append(segs, reviewSeg{pal.AccentBright, "  " + words, true})
	}
	at := 1
	for _, s := range segs {
		at += ansi.StringWidth(s.text)
	}
	return append(segs, m.reviewWhoWords(at, pal)...)
}

func (m *OS) reviewListLines(width, paneH int, pal *chromekit.Palette) []string {
	r := &m.review
	out := make([]string, paneH)
	if r.file != r.listShown || r.pageRows > paneH {
		r.listShown = r.file
		if r.file < r.listScroll {
			r.listScroll = r.file
		}
		if r.file >= r.listScroll+paneH {
			r.listScroll = r.file - paneH + 1
		}
	}
	r.listScroll = min(max(r.listScroll, 0), max(len(r.files)-paneH, 0))
	for i := range paneH {
		idx := r.listScroll + i
		if idx >= len(r.files) {
			out[i] = reviewSpaces(width, pal.Surface)
			continue
		}
		e := r.files[idx]
		status := "-"
		if e.file != nil {
			status = e.file.Status
		}
		counts := reviewFileCounts(*r, e)
		st := chromekit.RowState{Cursor: idx == r.file, Focused: r.listFocus}
		mark, markFg := " ", pal.AccentBright
		bg := pal.Ground(st, pal.Surface)
		fg := pal.FgDim
		if st.Cursor {
			fg = pal.Fg
			if st.Focused {
				mark = chromekit.SigilMark()
			}
		}
		if o := r.fileOrigin(e.file); mark == " " && o > 0 {
			mark, markFg = "●", r.reviewAuthorInk(o, pal)
			if chromekit.UseASCII() {
				mark = "*"
			}
		}
		back := 0
		if r.listFocus {
			back = r.listBack
		}
		path := reviewListPath(reviewText(e.path), reviewListPathWidth(width, counts), back)
		pad := max(width-3-ansi.StringWidth(path)-ansi.StringWidth(counts), 1)
		out[i] = pal.Row(reviewPaint([]reviewSeg{
			{markFg, mark, false},
			{reviewStatusColor(status, pal), status + " ", false},
			{fg, path + strings.Repeat(" ", pad), idx == r.file},
			{pal.FgMute, counts, false},
		}, width, bg), width, st, pal.Surface)
	}
	return out
}

func reviewListPathWidth(width int, counts string) int {
	return max(width-4-ansi.StringWidth(counts), 1)
}

func reviewPathOverflow(r reviewState, e reviewFileEntry, width int) int {
	return max(ansi.StringWidth(reviewText(e.path))-reviewListPathWidth(width, reviewFileCounts(r, e)), 0)
}

func reviewListPath(path string, pathW, back int) string {
	w := ansi.StringWidth(path)
	if w <= pathW {
		return path
	}
	ell := chromekit.Ellipsis()
	ellW := ansi.StringWidth(ell)
	start := max(w-pathW-back, 0)
	end := start + pathW
	head, tail := "", ""
	if start > 0 {
		head = ell
		start += ellW
	}
	if end < w {
		tail = ell
		end -= ellW
	}
	if end <= start {
		return ansi.Truncate(path, pathW, ell)
	}
	return head + ansi.Cut(path, start, end) + tail
}

func reviewStatusColor(status string, pal *chromekit.Palette) color.Color {
	switch status {
	case review.StatusAdded, review.StatusUntracked:
		return pal.Success
	case review.StatusDeleted:
		return pal.Warn
	}
	return pal.Info
}

func (m *OS) reviewDiffLines(width, paneH int, look *reviewLook) []string {
	r := &m.review
	pal := look.pal
	out := make([]string, paneH)
	r.rowsWidth, r.pageRows = width, paneH
	var rows []reviewRow
	if r.diff != nil {
		rows = m.reviewRows(width)
		r.frameRows, r.frameRowsSet = rows, true
	}
	if r.cursor >= len(rows) {
		r.cursor = max(len(rows)-1, 0)
	}
	r.cursor = reviewNoteStart(rows, r.cursor)
	selNote := -1
	if r.cursor < len(rows) && rows[r.cursor].kind == reviewRowNote {
		selNote = rows[r.cursor].note
	}
	focus := r.cursor
	if r.editor != nil && r.editor.kind == reviewEditNote {
		for i, row := range rows {
			if row.kind == reviewRowEditor {
				focus = i
			}
		}
	}
	if focus < r.scroll {
		r.scroll = focus
	}
	end := focus
	for end+1 < len(rows) && rows[end+1].kind == reviewRowNote && end+1-focus < paneH {
		end++
	}
	if end >= r.scroll+paneH {
		r.scroll = min(end-paneH+1, focus)
	}
	r.scroll = max(min(r.scroll, len(rows)-paneH), 0)

	var file *review.File
	if e := r.currentFile(); e != nil {
		file = e.file
		if e.path != r.xPath {
			r.xPath, r.xOff = e.path, 0
		}
	}
	d := reviewDraw{m: m, look: look, file: file, width: width, numW: reviewNumW(file), split: m.reviewSplitOn(width)}
	r.editorAt = 0
	for i := range paneH {
		idx := r.scroll + i
		switch {
		case r.diff == nil && i == 0:
			text := "Reading the changes."
			if r.loadErr != "" {
				text = r.loadErr
			}
			out[i] = reviewPaint([]reviewSeg{{pal.FgDim, " " + text, false}}, width, pal.Surface)
			continue
		case r.diff != nil && len(r.files) == 0 && i == 0:
			text := "No changes against " + reviewText(r.diff.Base) + "."
			if r.reviewFiltered() && len(r.diff.Files) > 0 {
				text = "The filter hides all files. Press @ to change it."
			} else if r.diff.Against != "" {
				text = "No difference between the two attempts."
			} else if r.diff.Uncommitted {
				text = "No uncommitted changes. Press b to set a base."
				if r.query.Uncommitted {
					text = "No uncommitted changes. Press u to use the base."
				}
			}
			out[i] = reviewPaint([]reviewSeg{{pal.FgDim, " " + text, false}}, width, pal.Surface)
			continue
		case idx >= len(rows):
			out[i] = reviewSpaces(width, pal.Surface)
			continue
		}
		sel := idx == r.cursor || (selNote >= 0 && rows[idx].kind == reviewRowNote && rows[idx].note == selNote)
		out[i] = d.row(rows[idx], chromekit.RowState{Cursor: sel, Focused: !r.listFocus})
		if rows[idx].kind == reviewRowEditor {
			r.editorAt = i + 1
		}
	}
	return out
}

type reviewDraw struct {
	m     *OS
	look  *reviewLook
	file  *review.File
	width int
	numW  int
	split bool
}

func (d reviewDraw) row(row reviewRow, st chromekit.RowState) string {
	if row.kind == reviewRowLine {
		return d.rowBody(row, st)
	}
	return d.look.pal.Mark(d.rowBody(row, st), st)
}

func reviewCursorTint(bg color.Color, pal *chromekit.Palette, st chromekit.RowState) color.Color {
	if pal.Depth == chromekit.Depth16 {
		return bg
	}
	t := 0.24
	if !st.Focused {
		t = 0.12
	}
	return chromekit.Shown(chromekit.MixColors(bg, pal.Accent, t))
}

func (d reviewDraw) rowBody(row reviewRow, st chromekit.RowState) string {
	pal, dv := d.look.pal, d.look.dv
	cursor := st.Cursor
	mark, markInk := " ", pal.AccentBright
	if cursor && st.Focused && (row.kind != reviewRowNote || row.first) {
		mark = chromekit.SigilMark()
	} else if row.kind == reviewRowLine && d.file != nil {
		switch ln := d.file.Hunks[row.hunk].Lines[row.line]; {
		case ln.Op != "context" && ln.Origin > 0:
			mark, markInk = reviewAuthorBar(), d.m.review.reviewAuthorInk(ln.Origin, pal)
		case ln.Moved > 0:
			mark, markInk = reviewAuthorBar(), d.look.dv.MoveInk()
		}
	}
	markCell := func(bg color.Color) string {
		if mark == " " {
			return reviewSpaces(1, bg)
		}
		return reviewInk(mark, chromekit.Readable(markInk, bg), bg)
	}
	rowBg := func(bg color.Color) color.Color {
		if cursor {
			return pal.Ground(st, bg)
		}
		return bg
	}
	rest := d.width - 1
	switch row.kind {
	case reviewRowInfo:
		bg := rowBg(pal.Surface)
		return markCell(bg) + reviewPaint([]reviewSeg{{pal.FgDim, " " + row.text, false}}, rest, bg)
	case reviewRowReverted:
		bg := rowBg(pal.Surface)
		return markCell(bg) + reviewPaint([]reviewSeg{{pal.Warning, " " + row.text, false}}, rest, bg)
	case reviewRowHunk:
		bg := d.look.hunkBg
		if cursor {
			bg = reviewCursorTint(bg, pal, st)
		}
		header := d.file.Hunks[row.hunk].Header
		head, ctx := reviewSplitHeader(reviewText(header))
		fold, folded := reviewFoldOpen(), false
		if e := d.m.review.currentFile(); e != nil && d.m.review.reviewFolded(e.path, header) {
			fold, folded = reviewFoldShut(), true
			ctx += "  " + reviewCount(len(d.file.Hunks[row.hunk].Lines), "line") + " folded"
		}
		var stage reviewSeg
		switch d.m.review.reviewHunkMark(d.file, row.hunk) {
		case review.InIndex:
			stage = reviewSeg{chromekit.Readable(pal.Success, bg), "staged ", true}
		case review.InIndex | review.InWork:
			stage = reviewSeg{chromekit.Readable(pal.Warning, bg), "partly staged ", true}
		}
		var right []reviewSeg
		if e := d.m.review.currentFile(); e != nil && d.m.review.reviewHunkFresh(e.path, d.file.Hunks[row.hunk]) {
			right = append(right, reviewSeg{chromekit.Readable(pal.AccentBright, bg), "  new", true})
		}
		chipAt, chipW := 0, 0
		if chip := d.m.review.reviewHunkChipAt(d.file, row.hunk, pal, bg, time.Now()); chip != nil {
			right = append(right, reviewSeg{nil, "  ", false})
			for _, s := range right {
				chipAt += ansi.StringWidth(s.text)
			}
			for _, s := range chip {
				chipW += ansi.StringWidth(s.text)
			}
			right = append(right, chip...)
			right = append(right, reviewSeg{nil, " ", false})
		}
		if stage.text != "" {
			right = append(right, reviewSeg{nil, "  ", false}, stage)
		}
		rightW := 0
		for _, s := range right {
			rightW += ansi.StringWidth(s.text)
		}
		if rightW > rest/2 {
			right, rightW, chipW = nil, 0, 0
			if stage.text != "" {
				right, rightW = []reviewSeg{{nil, "  ", false}, stage}, ansi.StringWidth(stage.text)+2
			}
		}
		left := max(rest-rightW, 0)
		if f := &d.m.review.filter; chipW > 0 {
			if f.chips == nil {
				f.chips = map[int][2]int{}
			}
			f.chips[row.hunk] = [2]int{1 + left + chipAt, 1 + left + chipAt + chipW}
		} else {
			delete(f.chips, row.hunk)
		}
		line := reviewPaint([]reviewSeg{
			{chromekit.Readable(pal.FgDim, bg), " " + fold, folded},
			{chromekit.Readable(pal.Info, bg), " " + head, false},
			{chromekit.Readable(pal.FgDim, bg), ctx, false},
		}, left, bg)
		if rightW > 0 {
			for i := range right {
				if right[i].fg == nil {
					right[i].fg = chromekit.Readable(pal.FgDim, bg)
				}
			}
			line += reviewPaint(right, rest-left, bg)
		}
		return markCell(bg) + line
	case reviewRowLine:
		if d.split {
			return d.splitLine(row, st, markCell)
		}
		return d.unifiedLine(row, st, markCell)
	case reviewRowNote, reviewRowEditor:
		indent := reviewNoteIndent(d.file, d.split)
		bg := d.look.noteBg
		if cursor {
			bg = reviewCursorTint(bg, pal, st)
		}
		lead := markCell(dv.GutterBg(diffview.Context, cursor)) + dv.BlankGutter(diffview.Context, cursor, indent-1)
		if d.file == nil || len(d.file.Hunks) == 0 {
			lead = markCell(bg)
		}
		room := d.width - indent
		if row.kind == reviewRowNote {
			n := d.m.review.notes[row.note]
			fg := pal.Warning
			if n.SentAt > 0 {
				fg = pal.FgMute
			}
			if n.Outdated {
				fg = pal.FgDim
			}
			fg = chromekit.Readable(fg, bg)
			return lead + reviewPaint([]reviewSeg{{fg, reviewBar() + " ", false}, {fg, row.text, false}}, room, bg)
		}
		ed := d.m.review.editor
		if ed == nil {
			return lead + reviewSpaces(room, bg)
		}
		segs := d.m.reviewEditorLabel(ed, pal, bg)
		labelW := 0
		for _, s := range segs {
			labelW += ansi.StringWidth(s.text)
		}
		draft := reviewText(ed.draft)
		space := room - labelW - 1
		if ansi.StringWidth(draft) > space && space > 0 {
			draft = ansi.TruncateLeft(draft, ansi.StringWidth(draft)-space, "")
		}
		return lead + reviewPaint(append(segs, reviewSeg{chromekit.Readable(pal.Fg, bg), draft + "_", false}), room, bg)
	}
	return reviewSpaces(d.width, pal.Surface)
}

func reviewSplitHeader(h string) (string, string) {
	if strings.HasPrefix(h, "@@") {
		if i := strings.Index(h[2:], "@@"); i >= 0 {
			return h[:i+4], h[i+4:]
		}
	}
	return h, ""
}

func (d reviewDraw) shownKind(ln review.Line) diffview.Kind {
	if d.m.review.reviewLineHidden(ln) {
		return diffview.Context
	}
	return lineKind(ln)
}

func lineKind(ln review.Line) diffview.Kind {
	switch {
	case ln.Moved > 0 && ln.Op == review.OpAdd:
		return diffview.MovedTo
	case ln.Moved > 0 && ln.Op == review.OpDelete:
		return diffview.MovedFrom
	}
	return opKind(ln)
}

func opKind(ln review.Line) diffview.Kind {
	switch ln.Op {
	case review.OpAdd:
		return diffview.Add
	case review.OpDelete:
		return diffview.Delete
	}
	return diffview.Context
}

func reviewMoveNote(lines []review.Line, l int) string {
	ln := lines[l]
	if ln.Moved <= 0 {
		return ""
	}
	if l > 0 {
		if p := lines[l-1]; p.Op == ln.Op && p.Moved == ln.Moved-1 && p.MovedPath == ln.MovedPath {
			return ""
		}
	}
	where := strconv.Itoa(ln.Moved)
	if ln.MovedPath != "" {
		where = ln.MovedPath + ":" + where
	}
	if ln.Op == review.OpDelete {
		return "  (moved to " + where + ")"
	}
	return "  (moved from " + where + ")"
}

func (d reviewDraw) code(h, l int, kind diffview.Kind, cursor bool, width int) string {
	hl := d.m.review.reviewHunk(d.file, h, l)
	text, spans := hl.text[l], hl.spans[l]
	if d.file.Hunks[h].Lines[l].NoNewline {
		end := len(text)
		text += "  (no newline at end)"
		spans = append(spans[:len(spans):len(spans)], diffview.Span{Start: end, End: len(text), Class: diffview.Meta})
	}
	if note := reviewMoveNote(d.file.Hunks[h].Lines, l); note != "" {
		end := len(text)
		text += note
		spans = append(spans[:len(spans):len(spans)], diffview.Span{Start: end, End: len(text), Class: diffview.Meta})
	}
	return d.look.dv.CodeRanges(text, spans, hl.changed[l], kind, cursor, d.m.review.xOff, width)
}

func (d reviewDraw) scrolled(h, l int) bool {
	x := d.m.review.xOff
	if x <= 0 {
		return false
	}
	text := d.m.review.reviewHunk(d.file, h, -1).text[l]
	return strings.TrimSpace(ansi.Truncate(text, x, "")) != ""
}

func (d reviewDraw) unifiedLine(row reviewRow, st chromekit.RowState, markCell func(color.Color) string) string {
	dv, pal := d.look.dv, d.look.pal
	cursor := st.Cursor
	ln := d.file.Hunks[row.hunk].Lines[row.line]
	kind, shown := lineKind(ln), d.shownKind(ln)
	gw := d.numW + 1
	codeW := d.width - 1 - 2*gw - diffview.SignWidth
	lead, oldNum, newNum := markCell(dv.GutterBg(shown, cursor)), dv.Gutter(ln.Old, gw, shown, cursor), dv.Gutter(ln.New, gw, shown, cursor)
	sign, code := dv.Sign(kind, cursor, d.scrolled(row.hunk, row.line)), d.code(row.hunk, row.line, shown, cursor, codeW)
	if pal.Depth == chromekit.Depth16 {
		return pal.Mark(lead+oldNum+newNum, st) + sign + code
	}
	return lead + oldNum + newNum + sign + code
}

func (d reviewDraw) splitLine(row reviewRow, st chromekit.RowState, markCell func(color.Color) string) string {
	dv, pal := d.look.dv, d.look.pal
	cursor := st.Cursor
	lines := d.file.Hunks[row.hunk].Lines
	var left, right int
	switch lines[row.line].Op {
	case review.OpDelete:
		left, right = row.line, -1
	case review.OpContext:
		left, right = row.line, row.line
	default:
		left, right = row.other, row.line
	}
	gw := d.numW + 1
	avail := d.width - 2 - 2*(gw+diffview.SignWidth)
	leftW := avail / 2
	side := func(lead string, l int, num func(review.Line) int, w int) string {
		var gutter, sign, code string
		if l < 0 {
			gutter = dv.BlankGutter(diffview.Missing, cursor, gw)
			sign, code = dv.Sign(diffview.Missing, cursor, false), dv.Blank(diffview.Missing, cursor, w)
		} else {
			ln := lines[l]
			kind, shown := lineKind(ln), d.shownKind(ln)
			gutter = dv.Gutter(num(ln), gw, shown, cursor)
			sign, code = dv.Sign(kind, cursor, d.scrolled(row.hunk, l)), d.code(row.hunk, l, shown, cursor, w)
		}
		if pal.Depth == chromekit.Depth16 {
			return pal.Mark(lead+gutter, st) + sign + code
		}
		return lead + gutter + sign + code
	}
	first := diffview.Missing
	if left >= 0 {
		first = d.shownKind(lines[left])
	}
	rule := reviewInk(vtGlyph(), chromekit.Structure(pal.Surface), pal.Surface)
	return side(markCell(dv.GutterBg(first, cursor)), left, func(ln review.Line) int { return ln.Old }, leftW) + rule +
		side("", right, func(ln review.Line) int { return ln.New }, avail-leftW)
}

func (m *OS) reviewFooter(width int, pal *chromekit.Palette) string {
	r := &m.review
	if ed := r.editor; ed != nil {
		switch ed.kind {
		case reviewEditBase:
			return m.reviewPromptLine("Base: ", ed.draft, []overlay.Hint{{Key: overlay.EnterGlyph, Label: "diff from it (empty: the default)"}, {Key: "esc", Label: "cancel"}}, width, pal)
		case reviewEditVerify:
			return m.reviewPromptLine("Run in every attempt: ", ed.draft, []overlay.Hint{{Key: overlay.EnterGlyph, Label: "run"}, {Key: "esc", Label: "cancel"}}, width, pal)
		}
		if ed.saving {
			return reviewPaint([]reviewSeg{{pal.FgDim, " Saving the note", false}}, width, pal.Surface)
		}
		hints := []overlay.Hint{{Key: overlay.EnterGlyph, Label: "save"}, {Key: "esc", Label: "drop"}}
		if rs := m.reviewReceivers(); ed.draft == "" && len(rs) > 1 {
			i := -1
			for idx, x := range rs {
				if x.to == ed.to {
					i = idx
					break
				}
			}
			hints = append(hints, overlay.Hint{Key: "@", Label: "to " + rs[(i+1)%len(rs)].name})
		}
		return m.reviewFooterHints(hints, width, pal)
	}
	if r.filter.menu {
		return m.reviewWhoMenuLine(width, pal)
	}
	if r.revertAsk != nil {
		return m.reviewAskLine("Revert your own lines in "+reviewText(r.revertAsk.path)+"? Nothing else keeps a copy.", []overlay.Hint{{Key: "y", Label: "revert"}, {Key: "n", Label: "keep"}}, width, pal)
	}
	return m.reviewFooterHints(m.reviewKeyHints(), width, pal)
}

func (m *OS) reviewPromptLine(label, draft string, hints []overlay.Hint, width int, pal *chromekit.Palette) string {
	keys := reviewHintStrip(hints, pal)
	at := width - ansi.StringWidth(keys) - 1
	spans := make([]reviewHintSpan, 0, len(hints))
	for i, p := range reviewHintParts(hints, pal) {
		w := ansi.StringWidth(p)
		spans = append(spans, reviewHintSpan{x0: at, x1: at + w, key: reviewHintKey(hints[i])})
		at += w + 2
	}
	m.reviewRecordHints(spans, 1)
	room := max(width-2-ansi.StringWidth(label)-1-2-ansi.StringWidth(keys), 4)
	text := reviewText(draft)
	if ansi.StringWidth(text) > room {
		text = ansi.TruncateLeft(text, ansi.StringWidth(text)-room, "")
	}
	line := reviewPaint([]reviewSeg{{pal.AccentBright, " " + label, true}, {pal.Fg, text + "_", false}}, width-ansi.StringWidth(keys)-1, pal.Surface)
	return line + keys + reviewSpaces(1, pal.Surface)
}

func (m *OS) reviewAskLine(question string, hints []overlay.Hint, width int, pal *chromekit.Palette) string {
	keys := reviewHintStrip(hints, pal)
	at := width - ansi.StringWidth(keys) - 1
	spans := make([]reviewHintSpan, 0, len(hints))
	for i, p := range reviewHintParts(hints, pal) {
		w := ansi.StringWidth(p)
		spans = append(spans, reviewHintSpan{x0: at, x1: at + w, key: reviewHintKey(hints[i])})
		at += w + 2
	}
	m.reviewRecordHints(spans, 1)
	line := reviewPaint([]reviewSeg{{pal.Warning, " " + question, true}}, width-ansi.StringWidth(keys)-1, pal.Surface)
	return line + keys + reviewSpaces(1, pal.Surface)
}

func (m *OS) reviewKey(action string) string {
	reg := m.KeybindRegistry
	if reg == nil {
		reg = defaultInboxKeys()
	}
	for _, k := range reg.Keys(config.TableReview, action) {
		if k = strings.TrimSpace(k); k != "" {
			return k
		}
	}
	return ""
}

func (m *OS) reviewKeyHints() []overlay.Hint {
	r := &m.review
	var hints []overlay.Hint
	add := func(key, label string) { hints = append(hints, overlay.Hint{Key: key, Label: label}) }
	against := r.query.Against != ""
	_, onNote := m.reviewNoteUnderCursor()
	if r.listFocus {
		add(overlay.EnterGlyph, "open file")
		add("tab", "diff")
	} else if !against && r.diff != nil {
		if onNote {
			add("e", "edit")
			add("x", "resolve")
		} else {
			add("c", "note")
		}
		m.reviewStageHints(add)
		if row, ok := m.reviewRowUnderCursor(); ok && row.hunk >= 0 && r.reviewIndexable() {
			add("X", "revert")
			add("o", "open")
			if m.AttachedHost == "" {
				add("O", "in files")
			}
		}
	}
	if n := r.unsentNotes(); n > 0 && !against {
		add("S", m.reviewSendWords())
	}
	if key := m.reviewKey(config.ActionReviewNextHunk); key != "" {
		add(key, "next hunk")
	}
	if r.live.on && !against {
		if r.follow.on {
			add("f", "stop following")
		} else {
			add("f", "follow")
		}
	}
	if !against && len(r.reviewWhoCounts()) > 1 {
		add("@", "who")
	}
	if key := m.reviewKey(config.ActionReviewNextFile); key != "" {
		add(key, "next file")
	}
	if e := r.currentFile(); e != nil && reviewSplitFits(e.file, m.reviewRowsWidth()) {
		if m.reviewSplitOn(m.reviewRowsWidth()) {
			add("s", "unified")
		} else {
			add("s", "split")
		}
	}
	if r.fan != nil && !against {
		add("w", "compare")
	}
	if !against {
		if r.query.Uncommitted {
			add("u", "since base")
		} else {
			add("u", "uncommitted only")
		}
		add("b", "base")
		if !onNote && !r.listFocus {
			add("C", "note hunk")
		}
	}
	if !r.listFocus {
		add("tab", "files")
	}
	add("r", "reload")
	if row, ok := m.reviewRowUnderCursor(); ok && row.kind == reviewRowHunk {
		if e := r.currentFile(); e != nil && e.file != nil && r.reviewFolded(e.path, e.file.Hunks[row.hunk].Header) {
			add(overlay.EnterGlyph, "unfold")
		} else {
			add(overlay.EnterGlyph, "fold")
		}
	}
	if m.TourHere() != "" {
		add(TourKey, tourHint)
	}
	if r.backToCompare {
		add("esc", "back")
	} else {
		add("esc", "close")
	}
	return hints
}
