package overlay

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// Dialog is a hairline micro-dialog: a muted frame with its title set
// into the top border, its key hints set into the bottom border, and an
// interior on bare canvas.
//
// It is the small end of a two-object grammar. A Panel is the surface-filled
// object for a list of many things; a Dialog is the object for one focused
// little thing, where a filled slab and a card-backed key chip inside a frame
// would be two greys in a box. The vocabulary is shared: the same hint wording,
// the same field sigil, the same casing.
//
// Width is the inner content width between the two border cells, so the
// rendered block is Width+2 cells across. Body lines carry their own leading
// pad, which keeps the column arithmetic in one place: the caller's.
type Dialog struct {
	Title string // sentence case, set into the top border
	Width int
	Body  string // pre-styled, multi-line; each line is canvas-filled
	// Hints name the same action with the same word in every dialog: choose
	// answers with the row under the cursor, cancel closes the dialog and
	// changes nothing, back returns to the step before.
	Hints []Hint
	// Room is how many rows the screen gives the dialog. When the dialog fits
	// with them, it draws one empty row above its body and one below, and in the
	// filled look one above its title when there is a row left for it. 0 draws
	// none, for a dialog that is not a text to read.
	Room int
	// Framed keeps the frame in the filled look, for a dialog that holds a
	// large preview over a pane.
	Framed bool
}

// MinDialogWidth is the narrowest inner width a dialog lays itself out at:
// below this the borders have nothing left to carry.
const MinDialogWidth = 8

// DialogFitWidth returns the inner width for a dialog that would prefer
// preferred columns on a screen screenW columns wide, leaving room for its two
// border cells.
func DialogFitWidth(preferred, screenW int) int {
	if screenW <= 0 {
		return preferred
	}
	return max(min(preferred, screenW-2), 1)
}

func dialogFrame() (tl, tr, bl, br, h, v string) {
	if chromekit.UseASCII() {
		return "+", "+", "+", "+", "-", "|"
	}
	if f := frame.Load(); f != nil {
		return f.TopLeft, f.TopRight, f.BottomLeft, f.BottomRight, f.Horizontal, f.Vertical
	}
	return "╭", "╮", "╰", "╯", "─", "│"
}

func edgeFrame() (tl, tr, bl, br, h, v string) {
	tl, tr, bl, br, h, v = dialogFrame()
	if strings.TrimSpace(tl+tr+bl+br+h+v) == "" {
		return "╭", "╮", "╰", "╯", "─", "│"
	}
	return tl, tr, bl, br, h, v
}

// EdgeBorder is edgeFrame as a lipgloss border, for a host surface that frames
// itself with lipgloss and puts no fill inside the frame, so the frame is its
// only edge: the scrollback browser and its help modal.
func EdgeBorder() lipgloss.Border {
	tl, tr, bl, br, h, v := edgeFrame()
	return lipgloss.Border{
		TopLeft: tl, TopRight: tr, BottomLeft: bl, BottomRight: br,
		Top: h, Bottom: h, Left: v, Right: v,
	}
}

// PanelFrame returns the corners and sides of a framed panel: the border
// style, or rounded at 16 colours when the border style draws nothing.
func PanelFrame(pal chromekit.Palette) (tl, tr, bl, br, h, v string) {
	if pal.Depth == chromekit.Depth16 {
		return edgeFrame()
	}
	return dialogFrame()
}

// DashRule returns a dashed internal separator, the micro-dialog's answer to a
// Panel's solid rule: lighter, so it divides without drawing a second frame.
func DashRule(width int, bg color.Color, pal chromekit.Palette) string {
	ch := chromekit.DashRuleGlyph()
	return Style(bg).Foreground(pal.FgMute).Render(strings.Repeat(ch, max(width, 0)))
}

// EnterKey names the return key for a hint strip: the glyph where it renders,
// the word where it does not. Three cells either way, like "esc" beside it.
func EnterKey() string {
	if chromekit.UseASCII() {
		return "enter"
	}
	return EnterGlyph
}

// EnterGlyph is the one glyph the return key is drawn with. A footer built
// once, before the terminal's glyph mode is known, names the key with it, and
// every hint strip draws it through hintKey, so it becomes "enter" in ASCII
// mode like a key named with EnterKey.
const EnterGlyph = "↵"

// HintKey names a hint's key as every hint strip draws it: the return key
// and the arrows become words in ASCII mode.
func HintKey(k string) string { return hintKey(k) }

func hintKey(k string) string {
	if k == EnterGlyph {
		return EnterKey()
	}
	if chromekit.UseASCII() {
		if word, ok := asciiArrowKeys[k]; ok {
			return word
		}
	}
	return k
}

var asciiArrowKeys = map[string]string{
	"↑↓": "up/down", "←→": "left/right",
	"↑": "up", "↓": "down", "←": "left", "→": "right",
}

// Cursor renders one cell as the text cursor: reverse video over the colours
// the row already carries, rather than a painted background. A bg-painted
// cursor vanishes on a monochrome terminal, which is the one place a cursor
// still has to be findable, and a block glyph tofus in ASCII mode.
func Cursor(ch string, bg, fg color.Color) string {
	if ch == "" {
		ch = " "
	}
	return Style(bg).Foreground(fg).Reverse(true).Render(ch)
}

// FitHintStrip renders key hints as one line on the given background, in the
// shape every footer uses, no wider than width. It fits the hints by the
// tiers a panel footer uses (see fitHints): modifier names shortened, then
// whole hints dropped by priority. A key or a label is never cut in the
// middle, and the esc hint stays. It returns the strip and its width. It is
// for a surface with a fixed room for a mode's keys, such as the dock.
func FitHintStrip(hints []Hint, width int, bg color.Color, pal chromekit.Palette) (string, int) {
	if len(hints) == 0 || width <= 0 {
		return "", 0
	}
	return renderHints(fitHints(hints, width, dialogSep), dialogSep, bg, pal)
}

// HintStripWidth is the width FitHintStrip draws hints at, with none dropped.
func HintStripWidth(hints []Hint) int {
	return hintsWidth(hints, dialogSep, false)
}

// NeedWidth is the inner width at which the hint strip shows every hint that
// is not optional, in the frame the current style draws.
func (d Dialog) NeedWidth() int {
	var need []Hint
	for _, h := range d.Hints {
		if h.Priority > HintOptional {
			need = append(need, h)
		}
	}
	if len(need) == 0 {
		return 0
	}
	return hintsWidth(need, dialogSep, false) + 3
}

func (d Dialog) padded(titled bool) (body string, above int) {
	rows := strings.Count(d.Body, "\n") + 3
	if titled {
		above = 1
	}
	if d.Room < rows+1+above {
		return d.Body, 0
	}
	return strings.Repeat("\n", above) + d.Body + "\n", above
}

// Render assembles the dialog and returns the rendered string plus the geometry
// of its interactive regions in dialog-relative coordinates.
func (d Dialog) Render(pal chromekit.Palette) (string, Geometry) {
	if raised(pal) && !d.Framed {
		return d.renderRaised(pal)
	}
	var above int
	d.Body, above = d.padded(true)
	bg := pal.Canvas
	w := max(d.Width, MinDialogWidth)
	tl, tr, bl, br, h, v := dialogFrame()

	ink := pal.FrameInk(pal.FgMute)
	if chromekit.CurrentLook().Framed() {
		ink = chromekit.MixColors(bg, pal.Fg, 0.20)
	}
	frame := Style(bg).Foreground(ink)
	rule := func(n int) string { return frame.Render(strings.Repeat(h, max(n, 0))) }

	top := frame.Render(tl)
	if title := Truncate(d.Title, max(w-3, 1)); title != "" {
		top += rule(1) +
			Style(bg).Render(" ") +
			edgeTitleStyle(bg, pal).Render(title) +
			Style(bg).Render(" ") +
			rule(w-lipgloss.Width(title)-3)
	} else {
		top += rule(w)
	}
	top += frame.Render(tr)

	fitted := fitHints(d.Hints, w-3, dialogSep)
	hints := fitted.Hints
	var strip string
	var stripW int
	if len(d.Hints) > 0 {
		strip, stripW = renderHints(fitted, dialogSep, bg, pal)
	}
	bottom := frame.Render(bl)
	if stripW > 0 {
		bottom += rule(w-stripW-3) + Style(bg).Render(" ") + strip + Style(bg).Render(" ") + rule(1)
	} else {
		bottom += rule(w)
	}
	bottom += frame.Render(br)

	side := frame.Render(v)
	lines := []string{top}
	for bodyLine := range strings.SplitSeq(d.Body, "\n") {
		if lipgloss.Width(bodyLine) > w {
			bodyLine = ansi.Truncate(bodyLine, w, "")
		}
		lines = append(lines, side+chromekit.Fill(bodyLine, w, bg)+side)
	}
	lines = append(lines, bottom)

	var hintRects []Rect
	if stripW > 0 {
		hintRects = make([]Rect, len(d.Hints))
		x, y := w-stripW-1, len(lines)-1
		for i, h := range hints {
			if i > 0 {
				x += dialogSep
			}
			hintRects[fitted.Index[i]] = Rect{X0: x, Y0: y, X1: x + hintWidth(h), Y1: y + 1}
			x += hintWidth(h)
		}
	}

	return strings.Join(lines, "\n"), Geometry{
		Width:      w + 2,
		Height:     len(lines),
		InnerWidth: w,
		BodyX:      1,
		BodyY:      1 + above,
		TitleBar:   Rect{X0: 0, Y0: 0, X1: w + 2, Y1: 1},
		Hints:      hintRects,
	}
}

func dialogTitleStyle(bg color.Color, pal chromekit.Palette) lipgloss.Style {
	t := kitlook.Slot(pal, "dialog.title", ui.Neutral, bg)
	return Style(bg).Foreground(t.Fg).Bold(t.Bold)
}

func edgeTitleStyle(bg color.Color, pal chromekit.Palette) lipgloss.Style {
	if chromekit.CurrentLook().Title == token.TitleEdge {
		return Style(bg).Foreground(pal.FgDim)
	}
	return Style(bg).Foreground(chromekit.Readable(pal.Accent, bg)).Bold(true)
}

func raisedTitle(title string, bg color.Color, pal chromekit.Palette) string {
	if title == "" {
		return ""
	}
	switch chromekit.CurrentLook().Title {
	case token.TitleTab:
		return Style(pal.Card).Foreground(pal.FgDim).Render(" " + title + " ")
	case token.TitlePlain, token.TitleEdge:
		return Style(bg).Foreground(pal.FgDim).Render(title)
	case token.TitleAccent:
		return Style(bg).Foreground(pal.Accent).Render(title)
	}
	return dialogTitleStyle(bg, pal).Render(title)
}

func (d Dialog) renderRaised(pal chromekit.Palette) (string, Geometry) {
	var above, air int
	d.Body, above = d.padded(d.Title != "")
	if above > 0 && d.Room >= strings.Count(d.Body, "\n")+4 {
		air = 1
	}
	bg := DialogGround(pal)
	w := max(d.Width, MinDialogWidth)
	totalW := w + 2
	side := Style(bg).Render(" ")

	top := side + side + raisedTitle(Truncate(d.Title, max(w-3, 1)), bg, pal)
	var lines []string
	if air > 0 {
		lines = append(lines, chromekit.Fill("", totalW, bg))
	}
	lines = append(lines, chromekit.Fill(top, totalW, bg))
	for bodyLine := range strings.SplitSeq(d.Body, "\n") {
		if lipgloss.Width(bodyLine) > w {
			bodyLine = ansi.Truncate(bodyLine, w, "")
		}
		lines = append(lines, side+chromekit.Fill(Reground(bodyLine, pal.Canvas, bg), w, bg)+side)
	}

	fitted := fitHints(d.Hints, w-1, dialogSep)
	var strip string
	var stripW int
	band := bg
	if len(d.Hints) > 0 {
		if l := chromekit.CurrentLook(); l == (token.Look{}) || l.Surface >= 2 {
			band = FieldGround(pal)
		}
		strip, stripW = renderHints(fitted, dialogSep, band, pal)
	}
	bottom := Style(band).Render(strings.Repeat(" ", max(w-stripW, 0))) + strip
	lines = append(lines, chromekit.Fill(bottom, totalW, band))

	var hintRects []Rect
	if stripW > 0 {
		hintRects = make([]Rect, len(d.Hints))
		x, y := w-stripW, len(lines)-1
		for i, h := range fitted.Hints {
			if i > 0 {
				x += dialogSep
			}
			hintRects[fitted.Index[i]] = Rect{X0: x, Y0: y, X1: x + hintWidth(h), Y1: y + 1}
			x += hintWidth(h)
		}
	}
	return strings.Join(lines, "\n"), Geometry{
		Width:      totalW,
		Height:     len(lines),
		InnerWidth: w,
		BodyX:      1,
		BodyY:      air + 1 + above,
		TitleBar:   Rect{X0: 0, Y0: air, X1: totalW, Y1: air + 1},
		Hints:      hintRects,
	}
}

// FieldLine draws a one-line text field with its caret, at most width cells:
// before is the text before the caret, at the character under it ("" at the
// end) and after the rest. A text wider than the room scrolls so the caret
// stays in view: the start of before goes first, then the end of after.
func FieldLine(before, at, after string, width int, bg, fg color.Color) string {
	if width <= 0 {
		return ""
	}
	caret := at
	if caret == "" {
		caret = " "
	}
	room := width - ansi.StringWidth(caret)
	for room >= 0 && ansi.StringWidth(before) > room && before != "" {
		_, size := firstRune(before)
		before = before[size:]
	}
	after = ansi.Truncate(after, max(room-ansi.StringWidth(before), 0), "")
	text := Style(bg).Foreground(fg)
	return text.Render(before) + Cursor(caret, bg, fg) + text.Render(after)
}

// FieldCaretCol is the column, from the field's left edge, where FieldLine
// draws the caret for the same before, at and width. A host parks the terminal
// cursor there so a screen reader can follow the caret.
func FieldCaretCol(before, at string, width int) int {
	if width <= 0 {
		return 0
	}
	if at == "" {
		at = " "
	}
	room := width - ansi.StringWidth(at)
	for room >= 0 && ansi.StringWidth(before) > room && before != "" {
		_, size := firstRune(before)
		before = before[size:]
	}
	return ansi.StringWidth(before)
}

// FieldLineSelect is FieldLine for a field with text selected: text, the
// caret's byte offset into it, and the selection's byte offsets [lo, hi). Every
// selected cell wears selBg with selFg, at 16 colours (selBg NoColor) in
// reverse. While a selection is up the caret is the cell at its moving end,
// bold and underlined in that cell's own colours, so it looks the same
// whichever way the selection grew, and never covers a selected cell's colour.
func FieldLineSelect(text string, caret, lo, hi, width int, bg, fg, selBg, selFg color.Color) string {
	if width <= 0 {
		return ""
	}
	caret = min(max(caret, 0), len(text))
	at := " "
	if caret < len(text) {
		at, _ = firstRune(text[caret:])
	}
	start := 0
	room := width - ansi.StringWidth(at)
	for room >= 0 && ansi.StringWidth(text[start:caret]) > room && start < caret {
		_, size := firstRune(text[start:])
		start += size
	}
	plain := Style(bg).Foreground(fg)
	sel := Style(selBg).Foreground(selFg)
	if selBg == nil || chromekit.IsNoColor(selBg) {
		sel = Style(bg).Foreground(fg).Reverse(true)
	}
	var b strings.Builder
	used := 0
	for i := start; i < len(text) || i == caret; {
		ch := " "
		size := 1
		if i < len(text) {
			ch, size = firstRune(text[i:])
		}
		w := ansi.StringWidth(ch)
		if used+w > width {
			break
		}
		style := plain
		if i >= lo && i < hi {
			style = sel
		}
		if i == caret {
			style = style.Bold(true).Underline(true)
		}
		b.WriteString(style.Render(ch))
		used += w
		if i >= len(text) {
			break
		}
		i += size
	}
	return b.String()
}

func firstRune(s string) (string, int) {
	for i := range s {
		if i > 0 {
			return s[:i], i
		}
	}
	return s, len(s)
}
