// Package scrollback provides a scrollback browser that parses terminal
// history into structured command-output blocks.
package scrollback

import (
	"bytes"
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

		output := ""
		styledOutput := ""
		if cMarker != nil {
			outEnd := 0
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

			if outEnd >= cMarker.AbsLine {
				output, styledOutput = extractLines(term, cMarker.AbsLine, outEnd)
			}
		}

		exitCode := -1
		if dMarker != nil {
			exitCode = dMarker.ExitCode
		}

		blocks = append(blocks, CommandBlock{
			Command:      command,
			Output:       output,
			StyledOutput: styledOutput,
			ExitCode:     exitCode,
			StartLine:    m.AbsLine,
			EndLine:      endLineForBlock(dMarker, cMarker, bMarker, term),
			Method:       "osc133",
		})
	}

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

	allText := make([]string, totalLines)
	sbLen := term.ScrollbackLen()
	eachRow(term, 0, sbLen-1, func(i int, cells []uv.Cell) { allText[i] = lineToText(cells) })
	for i := sbLen; i < totalLines; i++ {
		allText[i] = extractAbsLineText(term, i)
	}

	type promptLine struct {
		line int
		cmd  string
	}
	var prompts []promptLine

	for i, text := range allText {
		if text == "" {
			continue
		}
		if looksLikeOutput().MatchString(text) {
			continue
		}

		loc := promptPattern().FindStringSubmatchIndex(text)
		if loc == nil {
			continue
		}

		matchEnd := loc[1]
		cmd := strings.TrimSpace(text[matchEnd:])
		if cmd == "" || len(cmd) > 200 {
			continue
		}
		if looksLikeOutput().MatchString(cmd) {
			continue
		}
		if looksLikeFileEntry().MatchString(cmd) {
			continue
		}

		prompts = append(prompts, promptLine{line: i, cmd: cmd})
	}

	if len(prompts) == 0 {
		return nil
	}

	var blocks []CommandBlock
	for i, p := range prompts {
		outputStart := p.line + 1
		outputEnd := totalLines - 1
		if i+1 < len(prompts) {
			outputEnd = prompts[i+1].line - 1
		}

		output := ""
		styledOutput := ""
		if outputEnd >= outputStart {
			output, styledOutput = extractLines(term, outputStart, outputEnd)
		}

		blocks = append(blocks, CommandBlock{
			Command:      p.cmd,
			Output:       output,
			StyledOutput: styledOutput,
			ExitCode:     -1,
			StartLine:    p.line,
			EndLine:      outputEnd,
			Method:       "regex",
		})
	}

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
