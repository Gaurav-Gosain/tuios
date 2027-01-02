// Package scrollback provides a scrollback browser that parses terminal
// history into structured command-output blocks.
package scrollback

import (
	"bytes"
	"image/color"
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

// CommandBlock represents a single command and its output extracted from scrollback.
type CommandBlock struct {
	Command      string // command text (what the user typed)
	Output       string // plain text output
	StyledOutput string // ANSI-colored output (preserves terminal styling)
	ExitCode     int    // -1 if unknown
	StartLine    int    // absolute line index
	EndLine      int    // absolute line index (inclusive)
	Method       string // "osc133" or "regex": how this block was parsed
}

// DebugLogFunc can be set to capture parser diagnostic output.
var DebugLogFunc func(format string, args ...any)

func debugLog(format string, args ...any) {
	if DebugLogFunc != nil {
		DebugLogFunc(format, args...)
	}
}

// Source is the part of a pane that ParseBlocks reads: its screen, its
// history and its OSC 133 marks.
type Source interface {
	CellAt(x, y int) *uv.Cell
	Width() int
	Height() int
	ScrollbackLen() int
	ScrollbackLine(index int) uv.Line
	SemanticMarkers() *vt.SemanticMarkerList
}

// ParseBlocks extracts command blocks from the terminal's scrollback and screen.
// It uses OSC 133 markers when available, falling back to regex prompt detection.
func ParseBlocks(term Source) []CommandBlock {
	if term == nil {
		return nil
	}

	markers := term.SemanticMarkers()
	if markers != nil && markers.Len() > 0 {
		allMarkers := markers.Markers()
		debugLog("OSC 133: %d markers found", len(allMarkers))
		for i, m := range allMarkers {
			debugLog("  marker[%d]: type=%c absLine=%d col=%d exit=%d", i, m.Type, m.AbsLine, m.Col, m.ExitCode)
		}
		blocks := parseWithMarkers(term, allMarkers)
		if len(blocks) > 0 {
			debugLog("OSC 133: produced %d blocks", len(blocks))
			for i, b := range blocks {
				debugLog("  block[%d]: cmd=%q startLine=%d endLine=%d", i, b.Command, b.StartLine, b.EndLine)
			}
			return blocks
		}
		debugLog("OSC 133: markers present but produced 0 blocks, falling back to regex")
	} else {
		debugLog("OSC 133: no markers found, using regex fallback")
	}

	return parseWithRegex(term)
}

func parseWithMarkers(term Source, markers []vt.SemanticMarker) []CommandBlock {
	var blocks []CommandBlock

	var spans []blockSpan

	for i := range len(markers) {
		m := markers[i]
		if m.Type != vt.MarkerPromptStart {
			continue
		}

		var bMarker, cMarker, dMarker *vt.SemanticMarker
		nextPromptAbsLine := -1
		for j := i + 1; j < len(markers); j++ {
			switch markers[j].Type {
			case vt.MarkerCommandStart:
				if bMarker == nil {
					bMarker = &markers[j]
				}
			case vt.MarkerCommandExecuted:
				if cMarker == nil {
					cMarker = &markers[j]
				}
			case vt.MarkerCommandFinished:
				if dMarker == nil {
					dMarker = &markers[j]
				}
			case vt.MarkerPromptStart:
				nextPromptAbsLine = markers[j].AbsLine
				goto buildBlock
			}
			if dMarker != nil {
				break
			}
		}

		if nextPromptAbsLine < 0 {
			for j := i + 1; j < len(markers); j++ {
				if markers[j].Type == vt.MarkerPromptStart && markers[j].AbsLine > m.AbsLine {
					nextPromptAbsLine = markers[j].AbsLine
					break
				}
			}
		}

	buildBlock:
		if bMarker == nil {
			continue
		}

		if cMarker == nil && dMarker == nil {
			debugLog("  skipping A→B (absLine=%d col=%d): no C or D marker (unexecuted prompt)", bMarker.AbsLine, bMarker.Col)
			continue
		}

		command := ""
		if cMarker != nil && cMarker.CapturedText != "" {
			command = cMarker.CapturedText
		} else {
			var sb strings.Builder
			sb.WriteString(extractTextFromCol(term, bMarker.AbsLine, bMarker.Col))
			end := min(cmdEndLine(cMarker, dMarker, bMarker), bMarker.AbsLine+maxFallbackCommandLines)
			for line := bMarker.AbsLine + 1; line < end; line++ {
				sb.WriteByte('\n')
				sb.WriteString(extractAbsLineText(term, line))
			}
			command = cleanCommandText(sb.String())
		}
		command = strings.TrimSpace(command)
		if command == "" {
			continue
		}

		outFrom, outEnd := 0, -1
		if cMarker != nil {
			if dMarker != nil {
				outEnd = dMarker.AbsLine - 1
			} else {
				outEnd = term.ScrollbackLen() + term.Height() - 1
			}

			if nextPromptAbsLine >= 0 && outEnd >= nextPromptAbsLine {
				outEnd = nextPromptAbsLine - 1
				debugLog("  capping output at next prompt: outEnd=%d (nextPrompt=%d)", outEnd, nextPromptAbsLine)
			}

			if dMarker != nil && outEnd >= term.ScrollbackLen() {
				hasSubsequentExec := false
				for j := i + 1; j < len(markers); j++ {
					if markers[j].Type == vt.MarkerCommandExecuted && markers[j].AbsLine >= dMarker.AbsLine {
						hasSubsequentExec = true
						break
					}
				}
				if hasSubsequentExec {
					outEnd = min(outEnd, term.ScrollbackLen()-1)
					debugLog("  capping output at scrollback boundary: outEnd=%d (scrollbackLen=%d)", outEnd, term.ScrollbackLen())
				}
			}

			outFrom = cMarker.AbsLine
		}

		exitCode := -1
		if dMarker != nil {
			exitCode = dMarker.ExitCode
		}

		blockIdx := len(blocks)
		blocks = append(blocks, CommandBlock{
			Command:   command,
			ExitCode:  exitCode,
			StartLine: m.AbsLine,
			EndLine:   endLineForBlock(dMarker, cMarker, bMarker, term),
			Method:    "osc133",
		})
		if cMarker != nil && outEnd >= outFrom {
			spans = append(spans, blockSpan{blockIdx: blockIdx, from: outFrom, to: outEnd})
		}
	}

	fillBlockSpans(term, blocks, spans)
	reverseBlocks(blocks)
	return blocks
}

const maxFallbackCommandLines = 64

func cmdEndLine(c, d, b *vt.SemanticMarker) int {
	if c != nil {
		return c.AbsLine
	}
	if d != nil {
		return d.AbsLine
	}
	return b.AbsLine + 1
}

func endLineForBlock(d, c, b *vt.SemanticMarker, term Source) int {
	if d != nil {
		return d.AbsLine
	}
	if c != nil {
		return term.ScrollbackLen() + term.Height() - 1
	}
	return b.AbsLine
}

var promptPattern = lazyre.New(
	`^(\s*)` +
		`(` +
		`\w+@[\w.-]+\s*[$#]\s+|` +
		`\[[\w@. ~/-]{1,60}\]\s*[$#]\s+|` +
		`\$\s+` +
		`)`,
)

var looksLikeOutput = lazyre.New(
	`^(?:` +
		`[\s]*[drwx.\-lbcps]{10}|` +
		`[\s]*total\s+\d|` +
		`[\s]*[│├└─┌┐┘┬┤┼╭╮╰╯]+|` +
		`[\s]*\d+\s+\d+\s+\d+|` +
		`[\s]*[■●◆▪▸▹►▻→←↑↓＞]+` +
		`)`,
)

var looksLikeFileEntry = lazyre.New(
	`(?:` +
		`\d+\.?\d*\s*[KMGT]i?B|` +
		`\d{1,2}\s+(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\s|` +
		`^[.\-/~]\S*\s+\d|` +
		`^-{3,}` +
		`)`,
)

func parseWithRegex(term Source) []CommandBlock {
	totalLines := term.ScrollbackLen() + term.Height()
	if totalLines == 0 {
		return nil
	}

	type promptLine struct {
		line int
		cmd  string
	}
	var prompts []promptLine
	checkPrompt := func(i int, text string) {
		if text == "" || (strings.IndexByte(text, '$') < 0 && strings.IndexByte(text, '#') < 0) {
			return
		}
		if looksLikeOutput().MatchString(text) {
			return
		}
		loc := promptPattern().FindStringSubmatchIndex(text)
		if loc == nil {
			return
		}
		cmd := extractTextFromCol(term, i, loc[1])
		if cmd == "" || len(cmd) > 200 {
			return
		}
		if looksLikeOutput().MatchString(cmd) || looksLikeFileEntry().MatchString(cmd) {
			return
		}
		prompts = append(prompts, promptLine{line: i, cmd: cmd})
	}

	sbLen := term.ScrollbackLen()
	if tr, ok := term.(textRowSource); ok && sbLen > 0 {
		tr.ScrollbackTextRows(0, sbLen, func(i, _ int, text []byte) bool {
			if bytes.IndexByte(text, '$') >= 0 || bytes.IndexByte(text, '#') >= 0 {
				checkPrompt(i, trimTextRow(text))
			}
			return true
		})
	} else {
		eachRow(term, 0, sbLen-1, func(i int, cells []uv.Cell) { checkPrompt(i, lineToText(cells)) })
	}
	for i := sbLen; i < totalLines; i++ {
		checkPrompt(i, extractAbsLineText(term, i))
	}

	if len(prompts) == 0 {
		return nil
	}

	blocks := make([]CommandBlock, 0, len(prompts))
	spans := make([]blockSpan, 0, len(prompts))
	for i, p := range prompts {
		outputStart := p.line + 1
		outputEnd := totalLines - 1
		if i+1 < len(prompts) {
			outputEnd = prompts[i+1].line - 1
		}
		blockIdx := len(blocks)
		blocks = append(blocks, CommandBlock{
			Command:   p.cmd,
			ExitCode:  -1,
			StartLine: p.line,
			EndLine:   outputEnd,
			Method:    "regex",
		})
		if outputEnd >= outputStart {
			spans = append(spans, blockSpan{blockIdx: blockIdx, from: outputStart, to: outputEnd})
		}
	}

	fillBlockSpans(term, blocks, spans)
	reverseBlocks(blocks)
	return blocks
}

func extractTextFromCol(term Source, absLine, col int) string {
	full := extractAbsLineText(term, absLine)
	runes := []rune(full)
	if col >= len(runes) {
		return ""
	}
	return strings.TrimSpace(string(runes[col:]))
}

type cellIntoSource interface {
	CellInto(x, y int, dst *uv.Cell) bool
}

//go:noinline
func readSourceCell(term Source, ci cellIntoSource, x, y int, scratch *uv.Cell) *uv.Cell {
	if ci != nil {
		if ci.CellInto(x, y, scratch) {
			return scratch
		}
		return nil
	}
	return term.CellAt(x, y)
}

func extractAbsLineText(term Source, absLine int) string {
	sbLen := term.ScrollbackLen()
	if absLine < sbLen {
		return lineToText(term.ScrollbackLine(absLine))
	}
	screenY := absLine - sbLen
	if screenY >= term.Height() {
		return ""
	}
	w := term.Width()
	ci, _ := term.(cellIntoSource)
	var scratch uv.Cell
	var sb strings.Builder
	for x := range w {
		cell := readSourceCell(term, ci, x, screenY, &scratch)
		if cell != nil && cell.Content != "" {
			sb.WriteString(vt.CellText(cell.Content))
		} else {
			sb.WriteByte(' ')
		}
	}
	return strings.TrimRight(sb.String(), " ")
}

type wrapSource interface {
	RowSoftWrapped(y int) (wrapped, known bool)
	ScrollbackSoftWrapped(index int) (wrapped, known bool)
	RowPadded(y int) bool
	ScrollbackPadded(index int) bool
}

func rowWraps(term Source, absLine int) (wraps, padded bool) {
	ws, ok := term.(wrapSource)
	if !ok {
		return false, false
	}
	var known bool
	if sbLen := term.ScrollbackLen(); absLine < sbLen {
		wraps, known = ws.ScrollbackSoftWrapped(absLine)
		padded = ws.ScrollbackPadded(absLine)
	} else {
		wraps, known = ws.RowSoftWrapped(absLine - sbLen)
		padded = ws.RowPadded(absLine - sbLen)
	}
	return wraps && known, padded
}

func rowCells(term Source, absLine int) []uv.Cell {
	sbLen := term.ScrollbackLen()
	if absLine < sbLen {
		return term.ScrollbackLine(absLine)
	}
	y := absLine - sbLen
	if y >= term.Height() {
		return nil
	}
	cells := make([]uv.Cell, term.Width())
	ci, _ := term.(cellIntoSource)
	var scratch uv.Cell
	for x := range cells {
		if cell := readSourceCell(term, ci, x, y, &scratch); cell != nil {
			cells[x] = *cell
		}
	}
	return cells
}

type rowSource interface {
	ScrollbackRows(from, end int, fn func(index int, line uv.Line) bool)
}

type textRowSource interface {
	ScrollbackTextRows(from, end int, fn func(index, width int, text []byte) bool)
}

type styledRowSource interface {
	ScrollbackStyledRows(from, end int, fn func(index int, row []byte) bool)
}

var sixelLeadBytes = []byte(vt.SixelMarkerLead)

func trimTextRow(text []byte) string {
	if bytes.Contains(text, sixelLeadBytes) {
		return strings.TrimRightFunc(vt.StripSixelMarkers(string(text)), unicode.IsSpace)
	}
	return string(bytes.TrimRightFunc(text, unicode.IsSpace))
}

type browserStyleKey struct {
	fg, bg uint32
	fgKind uint8
	bgKind uint8
	attrs  uint8
}

type styledRowFilter struct {
	p        *ansi.Parser
	prefixes map[browserStyleKey]string
}

func (f *styledRowFilter) release() {
	if f.p != nil {
		ansi.PutParser(f.p)
		f.p = nil
	}
}

func (f *styledRowFilter) parser() *ansi.Parser {
	if f.p == nil {
		f.p = ansi.GetParser()
	}
	return f.p
}

func (f *styledRowFilter) prefix(k browserStyleKey) string {
	if k == (browserStyleKey{}) {
		return ""
	}
	if s, ok := f.prefixes[k]; ok {
		return s
	}
	if f.prefixes == nil {
		f.prefixes = make(map[browserStyleKey]string, 16)
	}
	var c uv.Cell
	c.Style.Attrs = k.attrs
	c.Style.Fg = decodeBrowserColor(k.fgKind, k.fg)
	c.Style.Bg = decodeBrowserColor(k.bgKind, k.bg)
	s := buildCellANSI(&c)
	f.prefixes[k] = s
	return s
}

func decodeBrowserColor(kind uint8, v uint32) color.Color {
	switch kind {
	case 1:
		return ansi.BasicColor(v)
	case 2:
		return ansi.IndexedColor(v)
	case 3:
		return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
	default:
		return nil
	}
}

func encodeBrowserColor(c color.Color) (uint8, uint32) {
	if c == nil {
		return 0, 0
	}
	switch v := c.(type) {
	case ansi.BasicColor:
		return 1, uint32(v)
	case ansi.IndexedColor:
		return 2, uint32(v)
	case color.RGBA:
		return 3, uint32(v.R)<<16 | uint32(v.G)<<8 | uint32(v.B)
	default:
		r, g, b, _ := c.RGBA()
		return 3, uint32(r>>8)<<16 | uint32(g>>8)<<8 | uint32(b>>8)
	}
}

func applySimpleSGR(k *browserStyleKey, params []byte) bool {
	if len(params) == 0 {
		*k = browserStyleKey{}
		return true
	}
	var vals [16]int
	n := 0
	cur := 0
	hasDigit := false
	for i := range params {
		b := params[i]
		switch {
		case b >= '0' && b <= '9':
			cur = cur*10 + int(b-'0')
			hasDigit = true
		case b == ';':
			if n >= len(vals) {
				return false
			}
			vals[n] = cur
			n++
			cur = 0
			hasDigit = false
		default:
			return false
		}
	}
	if n >= len(vals) {
		return false
	}
	if hasDigit || params[len(params)-1] == ';' {
		vals[n] = cur
		n++
	}
	for i := 0; i < n; i++ {
		p := vals[i]
		switch {
		case p == 0:
			*k = browserStyleKey{}
		case p == 1:
			k.attrs |= 1
		case p == 2:
			k.attrs |= 2
		case p == 3:
			k.attrs |= 4
		case p == 5:
			k.attrs |= 8
		case p == 6:
			k.attrs |= 16
		case p == 7:
			k.attrs |= 32
		case p == 8:
			k.attrs |= 64
		case p == 9:
			k.attrs |= 128
		case p == 22:
			k.attrs &^= 1 | 2
		case p == 23:
			k.attrs &^= 4
		case p == 25:
			k.attrs &^= 8 | 16
		case p == 27:
			k.attrs &^= 32
		case p == 28:
			k.attrs &^= 64
		case p == 29:
			k.attrs &^= 128
		case p >= 30 && p <= 37:
			k.fgKind, k.fg = 1, uint32(p-30)
		case p == 39:
			k.fgKind, k.fg = 0, 0
		case p >= 40 && p <= 47:
			k.bgKind, k.bg = 1, uint32(p-40)
		case p == 49:
			k.bgKind, k.bg = 0, 0
		case p >= 90 && p <= 97:
			k.fgKind, k.fg = 1, uint32(p-90+8)
		case p >= 100 && p <= 107:
			k.bgKind, k.bg = 1, uint32(p-100+8)
		case p == 38 || p == 48:
			if i+1 >= n {
				return false
			}
			mode := vals[i+1]
			var kind uint8
			var col uint32
			switch mode {
			case 5:
				if i+2 >= n {
					return false
				}
				kind, col = 2, uint32(vals[i+2]&0xff)
				i += 2
			case 2:
				if i+4 >= n {
					return false
				}
				kind = 3
				col = uint32(vals[i+2]&0xff)<<16 | uint32(vals[i+3]&0xff)<<8 | uint32(vals[i+4]&0xff)
				i += 4
			default:
				return false
			}
			if p == 38 {
				k.fgKind, k.fg = kind, col
			} else {
				k.bgKind, k.bg = kind, col
			}
		case p == 4 || p == 21 || p == 24 || p == 59:
		case p == 58:
			if i+1 >= n {
				return false
			}
			switch vals[i+1] {
			case 5:
				if i+2 >= n {
					return false
				}
				i += 2
			case 2:
				if i+4 >= n {
					return false
				}
				i += 4
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (f *styledRowFilter) appendTrimmed(dst, row []byte) []byte {
	if bytes.IndexByte(row, 0x1b) < 0 {
		return append(dst, bytes.TrimRightFunc(row, unicode.IsSpace)...)
	}
	var cur browserStyleKey
	on, end, reset := "", len(dst), false
	for len(row) > 0 {
		n := bytes.IndexByte(row, 0x1b)
		if n == 0 {
			if len(row) >= 2 && row[1] == '[' {
				j := 2
				for j < len(row) && row[j] >= 0x20 && row[j] <= 0x3f {
					j++
				}
				if j < len(row) && row[j] >= 0x40 && row[j] <= 0x7e {
					if row[j] == 'm' {
						if !applySimpleSGR(&cur, row[2:j]) {
							p := f.parser()
							seq, _, size, _ := ansi.DecodeSequence(row, ansi.NormalState, p)
							if ansi.HasCsiPrefix(seq) && p.Command() == 'm' {
								var st uv.Style
								st.Attrs = cur.attrs
								st.Fg = decodeBrowserColor(cur.fgKind, cur.fg)
								st.Bg = decodeBrowserColor(cur.bgKind, cur.bg)
								uv.ReadStyle(p.Params(), &st)
								cur.attrs = st.Attrs
								cur.fgKind, cur.fg = encodeBrowserColor(st.Fg)
								cur.bgKind, cur.bg = encodeBrowserColor(st.Bg)
							}
							row = row[size:]
							continue
						}
					}
					row = row[j+1:]
					continue
				}
			}
			if len(row) >= 2 && row[1] == ']' {
				j := 2
				for j < len(row) {
					if row[j] == 0x07 {
						j++
						break
					}
					if row[j] == 0x1b && j+1 < len(row) && row[j+1] == '\\' {
						j += 2
						break
					}
					j++
				}
				row = row[j:]
				continue
			}
			p := f.parser()
			seq, _, size, _ := ansi.DecodeSequence(row, ansi.NormalState, p)
			if ansi.HasCsiPrefix(seq) && p.Command() == 'm' {
				var st uv.Style
				st.Attrs = cur.attrs
				st.Fg = decodeBrowserColor(cur.fgKind, cur.fg)
				st.Bg = decodeBrowserColor(cur.bgKind, cur.bg)
				uv.ReadStyle(p.Params(), &st)
				cur.attrs = st.Attrs
				cur.fgKind, cur.fg = encodeBrowserColor(st.Fg)
				cur.bgKind, cur.bg = encodeBrowserColor(st.Bg)
			}
			row = row[size:]
			continue
		}
		if n < 0 {
			n = len(row)
		}
		if prefix := f.prefix(cur); prefix != on {
			if on != "" {
				dst = append(dst, "\x1b[0m"...)
			}
			dst = append(dst, prefix...)
			on = prefix
		}
		if text := bytes.TrimRightFunc(row[:n], unicode.IsSpace); len(text) > 0 {
			end, reset = len(dst)+len(text), on != ""
		}
		dst = append(dst, row[:n]...)
		row = row[n:]
	}
	dst = dst[:end]
	if reset {
		dst = append(dst, "\x1b[0m"...)
	}
	return dst
}

func eachRow(term Source, from, to int, fn func(i int, cells []uv.Cell)) {
	sbLen := term.ScrollbackLen()
	if rs, ok := term.(rowSource); ok && from < sbLen {
		end := min(to+1, sbLen)
		blanks := func(until int) {
			for ; from < until; from++ {
				fn(from, nil)
			}
		}
		rs.ScrollbackRows(from, end, func(i int, line uv.Line) bool {
			blanks(i)
			fn(i, line)
			from = i + 1
			return true
		})
		blanks(end)
	}
	for ; from <= to; from++ {
		fn(from, rowCells(term, from))
	}
}

func extractLines(term Source, from, to int) (text, styled string) {
	if to < from {
		return "", ""
	}
	var blk [1]CommandBlock
	var sp [1]blockSpan
	sp[0] = blockSpan{blockIdx: 0, from: from, to: to}
	fillBlockSpans(term, blk[:], sp[:])
	return blk[0].Output, blk[0].StyledOutput
}

func extractLinesCells(term Source, from, to int) (text, styled string) {
	var plain, ansiText []byte
	var pen cellPen
	eachRow(term, from, to, func(i int, cells []uv.Cell) {
		wraps, padded := false, false
		if i < to {
			wraps, padded = rowWraps(term, i)
		}
		if wraps && padded && len(cells) > 0 {
			cells = cells[:len(cells)-1]
		}
		plain = appendCellsText(plain, cells, wraps)
		ansiText = pen.appendStyledText(ansiText, cells, wraps)
		if i < to && !wraps {
			plain = append(plain, '\n')
			ansiText = append(ansiText, '\n')
		}
	})
	return string(bytes.TrimRight(plain, "\n ")), string(bytes.TrimRight(ansiText, "\n "))
}

type blockSpan struct {
	blockIdx int
	from, to int
}

func fillBlockSpans(term Source, blocks []CommandBlock, spans []blockSpan) {
	if len(spans) == 0 {
		return
	}
	sbLen := term.ScrollbackLen()
	tr, hasText := term.(textRowSource)
	sr, hasStyled := term.(styledRowSource)
	monotonic := hasText && hasStyled && spans[0].from >= 0 && spans[0].from < sbLen
	for k := 1; monotonic && k < len(spans); k++ {
		if spans[k].from <= spans[k-1].to {
			monotonic = false
		}
	}
	if !monotonic {
		for _, sp := range spans {
			blocks[sp.blockIdx].Output, blocks[sp.blockIdx].StyledOutput = extractLinesCells(term, sp.from, sp.to)
		}
		return
	}

	sbFrom := spans[0].from
	sbEnd := min(spans[len(spans)-1].to+1, sbLen)
	buf := make([]byte, 0, min((spans[0].to-spans[0].from+1)*48, 24576))
	var pen cellPen
	var sfilter styledRowFilter
	defer sfilter.release()

	walk := func(styled bool, iter func(fn func(i int, row []byte) bool)) {
		si, pos := 0, spans[0].from
		finish := func() {
			sp := spans[si]
			for ; pos < min(sp.to+1, sbLen); pos++ {
				if pos < sp.to {
					buf = append(buf, '\n')
				}
			}
			for i := max(sp.from, sbLen); i <= sp.to; i++ {
				cells := rowCells(term, i)
				wraps, padded := false, false
				if i < sp.to {
					wraps, padded = rowWraps(term, i)
				}
				if wraps && padded && len(cells) > 0 {
					cells = cells[:len(cells)-1]
				}
				if styled {
					buf = pen.appendStyledText(buf, cells, wraps)
				} else {
					buf = appendCellsText(buf, cells, wraps)
				}
				if i < sp.to && !wraps {
					buf = append(buf, '\n')
				}
			}
			s := string(bytes.TrimRight(buf, "\n "))
			if styled {
				blocks[sp.blockIdx].StyledOutput = s
			} else {
				blocks[sp.blockIdx].Output = s
			}
			buf = buf[:0]
			si++
			if si < len(spans) {
				pos = spans[si].from
			}
		}
		iter(func(i int, row []byte) bool {
			for si < len(spans) && i > spans[si].to {
				finish()
			}
			if si >= len(spans) {
				return false
			}
			sp := spans[si]
			if i < sp.from {
				return true
			}
			for ; pos < i; pos++ {
				if pos < sp.to {
					buf = append(buf, '\n')
				}
			}
			wraps, padded := false, false
			if i < sp.to {
				wraps, padded = rowWraps(term, i)
			}
			if wraps {
				cells := rowCells(term, i)
				if padded && len(cells) > 0 {
					cells = cells[:len(cells)-1]
				}
				if styled {
					buf = pen.appendStyledText(buf, cells, true)
				} else {
					buf = appendCellsText(buf, cells, true)
				}
			} else {
				if styled {
					buf = sfilter.appendTrimmed(buf, row)
				} else if bytes.Contains(row, sixelLeadBytes) {
					buf = append(buf, strings.TrimRightFunc(vt.StripSixelMarkers(string(row)), unicode.IsSpace)...)
				} else {
					buf = append(buf, bytes.TrimRightFunc(row, unicode.IsSpace)...)
				}
				if i < sp.to {
					buf = append(buf, '\n')
				}
			}
			pos = i + 1
			return true
		})
		for si < len(spans) {
			finish()
		}
	}

	walk(false, func(fn func(int, []byte) bool) {
		tr.ScrollbackTextRows(sbFrom, sbEnd, func(i, _ int, row []byte) bool { return fn(i, row) })
	})
	walk(true, func(fn func(int, []byte) bool) {
		sr.ScrollbackStyledRows(sbFrom, sbEnd, fn)
	})
}

func appendCellsText(out []byte, cells []uv.Cell, whole bool) []byte {
	start, covered := len(out), 0
	for i := range cells {
		cell := &cells[i]
		if covered > 0 {
			covered--
			if cell.Content == "" {
				continue
			}
		}
		if cell.Content == "" {
			out = append(out, ' ')
			continue
		}
		out = append(out, vt.CellText(cell.Content)...)
		covered = max(cell.Width-1, 0)
	}
	if whole {
		return out
	}
	return out[:start+len(bytes.TrimRightFunc(out[start:], unicode.IsSpace))]
}

func lineToText(line uv.Line) string {
	if line == nil {
		return ""
	}
	var sb strings.Builder
	for _, cell := range line {
		if cell.Content != "" {
			sb.WriteString(vt.CellText(cell.Content))
		} else {
			sb.WriteByte(' ')
		}
	}
	return strings.TrimRightFunc(sb.String(), unicode.IsSpace)
}

type cellPen struct {
	style  uv.Style
	prefix string
}

func (p *cellPen) of(cell *uv.Cell) string {
	st := uv.Style{Fg: cell.Style.Fg, Bg: cell.Style.Bg, Attrs: cell.Style.Attrs}
	if st == (uv.Style{}) {
		return ""
	}
	if st != p.style {
		p.style, p.prefix = st, buildCellANSI(cell)
	}
	return p.prefix
}

func (p *cellPen) appendStyledText(out []byte, cells []uv.Cell, whole bool) []byte {
	last := len(cells) - 1
	for ; !whole && last >= 0; last-- {
		if strings.TrimSpace(cells[last].Content) != "" {
			break
		}
	}
	covered, on := 0, ""
	for i := 0; i <= last; i++ {
		cell := &cells[i]
		content := cell.Content
		if covered > 0 {
			covered--
			if content == "" {
				continue
			}
		}
		covered = max(cell.Width-1, 0)
		if content == "" {
			content = " "
		}
		if prefix := p.of(cell); prefix != on {
			if on != "" {
				out = append(out, "\x1b[0m"...)
			}
			out = append(out, prefix...)
			on = prefix
		}
		out = append(out, content...)
	}
	if on != "" {
		out = append(out, "\x1b[0m"...)
	}
	return out
}

func buildCellANSI(cell *uv.Cell) string {
	var te ansi.Style

	if cell.Style.Fg != nil {
		te = te.ForegroundColor(cell.Style.Fg)
	}
	if cell.Style.Bg != nil {
		te = te.BackgroundColor(cell.Style.Bg)
	}

	attrs := cell.Style.Attrs
	if attrs&1 != 0 {
		te = te.Bold()
	}
	if attrs&2 != 0 {
		te = te.Faint()
	}
	if attrs&4 != 0 {
		te = te.Italic(true)
	}
	if attrs&32 != 0 {
		te = te.Reverse(true)
	}
	if attrs&128 != 0 {
		te = te.Strikethrough(true)
	}

	return te.String()
}

func cleanCommandText(text string) string {
	runes := []rune(text)
	for i, r := range runes {
		if isOutputGarbage(r) {
			cleaned := strings.TrimSpace(string(runes[:i]))
			if cleaned != "" {
				return cleaned
			}
			return text
		}
	}
	return text
}

func isOutputGarbage(r rune) bool {
	switch {
	case r >= 0x2500 && r <= 0x259F:
		return true
	case r >= 0x2800 && r <= 0x28FF:
		return true
	case r >= 0x3000 && r <= 0x9FFF:
		return true
	case r >= 0xF900 && r <= 0xFAFF:
		return true
	case r >= 0xE000 && r <= 0xF8FF:
		return true
	case r >= 0x1F000:
		return true
	}
	return false
}

func reverseBlocks(blocks []CommandBlock) {
	for i, j := 0, len(blocks)-1; i < j; i, j = i+1, j-1 {
		blocks[i], blocks[j] = blocks[j], blocks[i]
	}
}
