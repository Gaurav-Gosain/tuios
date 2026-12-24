package kit

import (
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
)

var (
	alertFill  = ui.DefineSlot("alert", ui.Spec{Bg: ui.Step, Fg: ui.Ink})
	alertBar   = ui.DefineSlot("alert.bar", ui.Spec{Bg: ui.Step, Fg: ui.Solid})
	alertIcon  = ui.DefineSlot("alert.icon", ui.Spec{Bg: ui.Step, Fg: ui.Mark})
	alertTitle = ui.DefineSlot("alert.title", ui.Spec{Bg: ui.Step, Fg: ui.Text, Attrs: cell.Bold})
	alertBody  = ui.DefineSlot("alert.body", ui.Spec{Bg: ui.Step, Fg: ui.Muted})
	alertClose = ui.DefineSlot("alert.close", ui.Spec{Bg: ui.Step, Fg: ui.Faint})
	alertFlat  = ui.DefineSlot("alert.flat", ui.Spec{Bg: ui.Fill, Fg: ui.Mark})
)

// Alert is a callout in the page: a block one step off its ground with a
// bar in its tone on the left, an icon, a bold title in the tone and a muted
// body that wraps. A tinted block was louder than the text it held. At 16
// colours it draws on the ground, with the bar and the icon in the tone.
type Alert struct {
	// ID, when set, adds a close mark at the top right. Update reports
	// Dismiss when it is clicked.
	ID   hit.ID
	Tone ui.Tone
	// Icon is drawn in the tone before the title. Zero picks one from Tone.
	Icon        rune
	Title, Body string

	closeAt   cell.Rect
	wrapBody  string
	wrapWidth int
	wrapLines []string
}

// Height is the rows the alert uses at width w: a row of space above and
// below, the title, and the body lines.
func (a *Alert) Height(w int) int {
	n := len(a.lines(w))
	if a.Title != "" {
		n++
	}
	return n + 2
}

func (a *Alert) lines(w int) []string {
	if a.Body == "" {
		return nil
	}
	tw := max(a.textWidth(w), 1)
	if a.wrapWidth == tw && a.wrapBody == a.Body {
		return a.wrapLines
	}
	a.wrapBody = a.Body
	a.wrapWidth = tw
	a.wrapLines = cellstr.Wrap(a.Body, tw, cellstr.WrapOptions{})
	return a.wrapLines
}

func (a *Alert) textWidth(w int) int {
	n := w - 6
	if a.ID != 0 {
		n -= 2
	}
	return n
}

// Update reports Dismiss for a click on the close mark.
func (a *Alert) Update(ev ui.Event) ui.Action {
	if a.ID == 0 || ev.Kind != ui.MouseEvent {
		return ui.Action{}
	}
	m := ev.Mouse
	if m.Action == ui.Press && m.Button == ui.Left && inside(a.closeAt, m.X, m.Y) {
		return ui.Action{Kind: ui.Dismiss}
	}
	return ui.Action{}
}

// Draw draws the alert in the top rows of r.
func (a *Alert) Draw(f *ui.Frame, r cell.Rect) {
	r.H = min(r.H, a.Height(r.W))
	if r.W < 8 || r.H <= 0 {
		return
	}
	tone := a.Tone
	if tone == ui.Neutral {
		tone = ui.Info
	}
	flat := f.Flat()
	fill, bar, icon, title, body, cl := alertFill, alertBar, alertIcon, alertTitle, alertBody, alertClose
	if flat {
		fill, bar, icon, title, body, cl = slotCard, alertFlat, alertFlat, fieldLabel, fieldHelp, toastClose
	}
	f.FillSlot(r, fill.Tone(tone), 0)
	bs := f.Style(bar.Tone(tone), 0)
	mark := '▌'
	if flat {
		mark = f.Glyph.Frame[5]
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		f.Set(r.X, y, mark, bs)
	}
	ic := a.Icon
	if ic == 0 {
		ic = '!'
		if f.Glyph == &ui.NerdGlyphs {
			ic = toneIcon(tone)
		}
	}
	y := r.Y + 1
	f.Set(r.X+2, y, ic, f.Style(icon.Tone(tone), 0))
	tw := a.textWidth(r.W)
	if a.Title != "" {
		f.TextCut(r.X+4, y, a.Title, f.Style(title.Tone(tone), 0), tw)
		y++
	}
	bst := f.Style(body.Tone(tone), 0)
	for _, l := range a.lines(r.W) {
		if y >= r.Y+r.H {
			break
		}
		f.TextCut(r.X+4, y, l, bst, tw)
		y++
	}
	a.closeAt = cell.Rect{}
	if a.ID != 0 {
		x := r.X + r.W - 3
		a.closeAt = cell.Rect{X: x - 1, Y: r.Y + 1, W: 3, H: 1}
		f.Set(x, r.Y+1, f.Glyph.Dismiss, f.Style(cl.Tone(tone), 0))
		f.Region(hit.Region{Rect: a.closeAt, ID: a.ID, Kind: hit.Button, Cursor: hit.CursorPointer})
	}
}
