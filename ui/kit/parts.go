// Package kit holds the components of tuios/ui. Stateless parts are
// functions that draw at a place and return the width drawn. Stateful parts
// keep their state in the model and embed behaviour from ui/behavior.
package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	slotCard       = ui.DefineSlot("card", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	slotCardFrame  = ui.DefineSlot("card.frame", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	slotBadge      = ui.DefineSlot("badge", ui.Spec{Fg: ui.Text, Bg: ui.Tint})
	slotBadgeCap   = ui.DefineSlot("badge.cap", ui.Spec{Fg: ui.Tint, Bg: ui.Fill})
	slotDot        = ui.DefineSlot("dot", ui.Spec{Fg: ui.Mark, Bg: ui.Fill})
	slotKbd        = ui.DefineSlot("kbd", ui.Spec{Fg: ui.Ink, Bg: ui.Step})
	slotHint       = ui.DefineSlot("hint", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	slotHintKey    = ui.DefineSlot("hint.key", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	slotButton     = ui.DefineSlot("button", ui.Spec{Fg: ui.OnSolid, Bg: ui.Solid})
	slotButtonCap  = ui.DefineSlot("button.cap", ui.Spec{Fg: ui.Solid, Bg: ui.Fill})
	slotButtonText = ui.DefineSlot("button.ghost", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	slotCheckOn    = ui.DefineSlot("check.on", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	slotCheckOff   = ui.DefineSlot("check.off", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	slotSep        = ui.DefineSlot("separator", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	slotBar        = ui.DefineSlot("progress.bar", ui.Spec{Fg: ui.Mark, Bg: ui.Fill, Tone: ui.Accent})
	slotTrack      = ui.DefineSlot("progress.track", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	slotSpinner    = ui.DefineSlot("spinner", ui.Spec{Fg: ui.Mark, Bg: ui.Fill, Tone: ui.Accent})
	slotEmptyIcon  = ui.DefineSlot("empty.icon", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
)

// Card fills r with ground g and draws its half-block lips on the rows above
// and below, over the current ground. At 16 colours it draws a frame there
// instead. It sets the context to g, clips drawing to r, and returns the
// context to put back.
func Card(f *ui.Frame, r cell.Rect, g token.Ground) ui.Ctx {
	if f.Flat() {
		prev := f.On(g, 0)
		f.FillSlot(r, slotCard, 0)
		drawFrame(f, r)
		f.Clip(r)
		return prev
	}
	f.Lips(r, g)
	prev := f.On(g, 0)
	f.FillSlot(r, slotCard, 0)
	f.Clip(r)
	return prev
}

func drawFrame(f *ui.Frame, r cell.Rect) {
	st := f.Style(slotCardFrame, 0)
	gl := f.Glyph.Frame
	x0, x1 := r.X-1, r.X+r.W
	f.Set(x0, r.Y-1, gl[0], st)
	f.Set(x1, r.Y-1, gl[1], st)
	f.Set(x0, r.Y+r.H, gl[2], st)
	f.Set(x1, r.Y+r.H, gl[3], st)
	for x := x0 + 1; x < x1; x++ {
		f.Set(x, r.Y-1, gl[4], st)
		f.Set(x, r.Y+r.H, gl[4], st)
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		f.Set(x0, y, gl[5], st)
		f.Set(x1, y, gl[5], st)
	}
}

// Badge draws label as a tinted pill with round caps, in tone, and returns
// its width.
func Badge(f *ui.Frame, x, y int, label string, tone ui.Tone) int {
	if f.Flat() {
		st := f.Style(ui.TextTone.Tone(tone), 0)
		return f.Text(x+1, y, label, st, 64) + 2
	}
	cp := f.Style(slotBadgeCap.Tone(tone), 0)
	body := f.Style(slotBadge.Tone(tone), 0)
	f.Set(x, y, f.Glyph.CapL, cp)
	n := f.Text(x+1, y, label, body, 64)
	f.Set(x+1+n, y, f.Glyph.CapR, cp)
	return n + 2
}

// BadgeWidth is the width Badge draws label at.
func BadgeWidth(f *ui.Frame, label string) int {
	return ui.Width(label) + 2
}

// Dot draws a status mark in tone and returns its width.
func Dot(f *ui.Frame, x, y int, tone ui.Tone) int {
	f.Set(x, y, f.Glyph.Dot, f.Style(slotDot.Tone(tone), 0))
	return 1
}

// Kbd draws a key as a chip one step off its ground and returns its width.
func Kbd(f *ui.Frame, x, y int, key string) int {
	st := f.Style(slotKbd, 0)
	f.Set(x, y, ' ', st)
	n := f.Text(x+1, y, key, st, len(key))
	f.Set(x+1+n, y, ' ', st)
	return n + 2
}

// KbdWidth is the width Kbd draws key at.
func KbdWidth(key string) int { return ui.Width(key) + 2 }

// Hint is a key and what it does, for a hint row.
type Hint struct {
	Key, Label string
	// Priority orders what to drop when the row is too narrow: the lowest
	// goes first.
	Priority int
}

// HintLook is how a hint draws its key.
type HintLook uint8

const (
	// ChipKeys draws each key as a Kbd chip.
	ChipKeys HintLook = iota
	// TextKeys draws each key in the accent colour with no chip. A long
	// row of hints stays quieter than the content it describes.
	TextKeys
)

func (h Hint) width(look HintLook) int {
	if look == TextKeys {
		return ui.Width(h.Key) + 1 + ui.Width(h.Label)
	}
	return KbdWidth(h.Key) + 1 + ui.Width(h.Label)
}

// HintWidth is the width a hint draws at with chip keys.
func HintWidth(h Hint) int { return h.width(ChipKeys) }

// HintLookOf is the hint look the frame's Look asks for.
func HintLookOf(f *ui.Frame) HintLook {
	if f.Look.Keys == token.KeysText {
		return TextKeys
	}
	return ChipKeys
}

// HintWidthAs is the width a hint draws at in look.
func HintWidthAs(h Hint, look HintLook) int { return h.width(look) }

// DrawHint draws one key chip and its muted label, and returns the width.
func DrawHint(f *ui.Frame, x, y int, h Hint) int { return DrawHintAs(f, x, y, h, ChipKeys) }

// DrawHintAs draws one hint in look and returns the width.
func DrawHintAs(f *ui.Frame, x, y int, h Hint, look HintLook) int {
	var n int
	if look == TextKeys {
		n = f.Text(x, y, h.Key, f.Style(slotHintKey, 0), 32)
	} else {
		n = Kbd(f, x, y, h.Key)
	}
	return n + 1 + f.Text(x+n+1, y, h.Label, f.Style(slotHint, 0), 64)
}

// Hints draws a row of hints in r, gap cells apart, with the keys the
// frame's Look asks for. When they do not fit it drops the lowest priority
// first, and keeps the order of the rest. It returns how many it drew.
func Hints(f *ui.Frame, r cell.Rect, hints []Hint, gap int) int {
	return HintsAs(f, r, hints, gap, HintLookOf(f))
}

// HintsAs is Hints with the keys drawn in look.
func HintsAs(f *ui.Frame, r cell.Rect, hints []Hint, gap int, look HintLook) int {
	return HintsWithHits(f, r, hints, gap, look, nil)
}

// HintsWithHits draws the same row as HintsAs and reports each visible
// hint's original index and bounds to hit.
func HintsWithHits(f *ui.Frame, r cell.Rect, hints []Hint, gap int, look HintLook, hit func(int, cell.Rect)) int {
	const maxHints = 32
	var keep [maxHints]bool
	n := min(len(hints), maxHints)
	total := 0
	for i := range n {
		keep[i] = true
		total += hints[i].width(look)
		if i > 0 {
			total += gap
		}
	}
	for total > r.W {
		drop := -1
		for i := range n {
			if keep[i] && (drop < 0 || hints[i].Priority < hints[drop].Priority) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		keep[drop] = false
		total -= hints[drop].width(look) + gap
	}
	x, drawn := r.X, 0
	for i := range n {
		if !keep[i] {
			continue
		}
		if drawn > 0 {
			x += gap
		}
		w := DrawHintAs(f, x, r.Y, hints[i], look)
		if hit != nil {
			hit(i, cell.Rect{X: x, Y: r.Y, W: w, H: 1})
		}
		x += w
		drawn++
	}
	return drawn
}

// ButtonKind is the look of a button.
type ButtonKind uint8

const (
	// Secondary is a quiet button one step off its ground.
	Secondary ButtonKind = iota
	// Primary is the accent as a solid fill: the default action.
	Primary
	// Danger is a solid danger fill: an action that destroys.
	Danger
	// Ghost is text only, with a fill on hover.
	Ghost
)

// ButtonWidth is the width Button draws label at.
func ButtonWidth(label string) int { return ui.Width(label) + 4 }

// ButtonKeyWidth is the width ButtonKey draws key and label at.
func ButtonKeyWidth(key, label string) int {
	if key == "" {
		return ButtonWidth(label)
	}
	return ui.Width(key) + 2 + ButtonWidth(label)
}

// ButtonKey draws a pill button with its shortcut key inside the pill, in a
// fainter ink before the label, and returns its width. An empty key draws
// Button.
func ButtonKey(f *ui.Frame, x, y int, key, label string, kind ButtonKind, st token.State) int {
	return button(f, x, y, key, label, kind, st)
}

// Button draws a pill button and returns its width. st carries Hover,
// Pressed, Focused and Disabled.
func Button(f *ui.Frame, x, y int, label string, kind ButtonKind, st token.State) int {
	return button(f, x, y, "", label, kind, st)
}

func button(f *ui.Frame, x, y int, key, label string, kind ButtonKind, st token.State) int {
	tone := ui.Neutral
	switch kind {
	case Primary:
		tone = ui.Accent
	case Danger:
		tone = ui.Danger
	}
	if st&token.Disabled != 0 {
		tone = ui.Neutral
	}
	var body, cp uint16
	switch {
	case kind == Ghost && st&(token.Hover|token.Pressed) == 0:
		body = f.Style(slotButtonText, st&token.Disabled)
		cp = body
	case kind == Ghost:
		body = f.Style(slotButton, st)
		cp = f.Style(slotButtonCap, st)
	default:
		body = f.Style(slotButton.Tone(tone), st&^token.Focused)
		cp = f.Style(slotButtonCap.Tone(tone), st&^token.Focused)
	}
	if st&token.Focused != 0 {
		body = f.Style(slotButtonFocus.Tone(tone), st&^token.Focused)
		if f.Theme.Depth() <= token.Color256 {
			body, cp = liftButton(f, body, cp)
		} else {
			cp = f.Style(slotButtonRing, 0)
		}
	}
	if st&(token.Hover|token.Pressed) != 0 && st&token.Disabled == 0 {
		c := f.Buf.Tab.StyleOf(cp)
		c.Bg = f.Buf.Tab.StyleOf(f.Style(slotButtonCap.Tone(tone), 0)).Bg
		cp = f.Buf.Tab.Style(c)
	}
	if st&token.Disabled != 0 && kind != Ghost {
		body = f.Style(slotButtonOff, 0)
		cp = f.Style(slotButtonOffCap, 0)
		if f.Flat() {
			body = f.Style(ui.TextFaint, 0)
		}
	}
	l, r := f.Glyph.CapL, f.Glyph.CapR
	if kind == Ghost && st&(token.Hover|token.Pressed) == 0 {
		l, r = ' ', ' '
	} else if f.Flat() && (tone == ui.Neutral || kind == Ghost) {
		l, r = '[', ']'
		cp = f.Style(ui.TextMuted, 0)
		if st&token.Disabled != 0 {
			cp = body
		}
	}
	f.Set(x, y, l, cp)
	f.Set(x+1, y, ' ', body)
	k := 0
	if key != "" {
		ks := f.Buf.Tab.StyleOf(body)
		ks.Attrs |= cell.Faint
		k = f.Text(x+2, y, key, f.Buf.Tab.Style(ks), 16)
		f.Set(x+2+k, y, ' ', body)
		f.Set(x+3+k, y, ' ', body)
		k += 2
	}
	n := f.Text(x+2+k, y, label, body, 64) + k
	f.Set(x+2+n, y, ' ', body)
	f.Set(x+3+n, y, r, cp)
	return n + 4
}

var (
	slotButtonOff    = ui.DefineSlot("button.disabled", ui.Spec{Fg: ui.Faint, Bg: ui.Step})
	slotButtonOffCap = ui.DefineSlot("button.disabled.cap", ui.Spec{Fg: ui.Step, Bg: ui.Fill})
)

var (
	slotButtonFocus = ui.DefineSlot("button.focus", ui.Spec{Fg: ui.OnSolid, Bg: ui.Solid, Attrs: cell.Bold})
	slotButtonRing  = ui.DefineSlot("button.focus.cap", ui.Spec{Fg: ui.Ring, Bg: ui.Fill})
)

func liftButton(f *ui.Frame, body, cp uint16) (uint16, uint16) {
	tab := f.Buf.Tab
	b, c := tab.StyleOf(body), tab.StyleOf(cp)
	b.Bg = blend(f, b.Bg, tab.StyleOf(f.Style(ui.TextInk, 0)).Fg, 0.2, token.RGB{})
	c.Fg = b.Bg
	return tab.Style(b), tab.Style(c)
}

// Checkbox draws a checkbox and its label and returns the width.
func Checkbox(f *ui.Frame, x, y int, label string, on bool, st token.State) int {
	g, s := f.Glyph.Box, slotCheckOff
	if on {
		g, s = f.Glyph.Check, slotCheckOn
	}
	if f.Flat() && f.Glyph == &ui.NerdGlyphs {
		if on {
			g = 'x'
		} else {
			g = ' '
		}
		lb := f.Style(ui.TextMuted, st)
		f.Set(x, y, '[', lb)
		f.Set(x+1, y, g, f.Style(s, st))
		f.Set(x+2, y, ']', lb)
		return 4 + f.Text(x+4, y, label, f.Style(ui.TextInk, st), 64)
	}
	f.Set(x, y, g, f.Style(s, st))
	return 2 + f.Text(x+2, y, label, f.Style(ui.TextInk, st), 64)
}

// Switch draws a switch and its label and returns the width.
func Switch(f *ui.Frame, x, y int, label string, on bool, st token.State) int {
	g, s := f.Glyph.Off, slotCheckOff
	if on {
		g, s = f.Glyph.On, slotCheckOn
	}
	f.Set(x, y, g, f.Style(s, st))
	if label == "" {
		return 1
	}
	return 2 + f.Text(x+2, y, label, f.Style(ui.TextInk, st), 64)
}

func fillRuneRow(f *ui.Frame, x0, x1, y int, r rune, st uint16) {
	if x0 >= x1 {
		return
	}
	c := f.ClipRect()
	if (r < 0x1100 || (r >= 0x2500 && r < 0x2580)) && y >= c.Y && y < c.Y+c.H && x0 >= c.X && x1 <= c.X+c.W {
		f.Buf.Fill(cell.Rect{X: x0, Y: y, W: x1 - x0, H: 1}, cell.Cell{Rune: uint32(r), Style: st, Width: 1})
		return
	}
	for x := x0; x < x1; x++ {
		f.Set(x, y, r, st)
	}
}

// Separator draws a hairline across r's first row.
func Separator(f *ui.Frame, r cell.Rect) {
	fillRuneRow(f, r.X, r.X+r.W, r.Y, f.Glyph.Rule, f.Style(slotSep, 0))
}

// Empty is an empty state: an icon, a title, a line of help and the key that
// gets the person out of it.
type Empty struct {
	Icon  rune
	Title string
	Body  string
	Hint  Hint
}

// Draw centres the empty state in r.
func (e Empty) Draw(f *ui.Frame, r cell.Rect) {
	rows := 1
	if e.Icon != 0 {
		rows += 2
	}
	if e.Body != "" {
		rows++
	}
	if e.Hint.Key != "" {
		rows += 2
	}
	y := r.Y + max(0, (r.H-rows)/2)
	center := func(w int) int { return r.X + max(0, (r.W-w)/2) }
	if e.Icon != 0 {
		f.Set(center(1), y, e.Icon, f.Style(slotEmptyIcon, 0))
		y += 2
	}
	f.Text(center(ui.Width(e.Title)), y, e.Title, f.Style(ui.TextStrong, 0), r.W)
	y++
	if e.Body != "" {
		f.TextCut(center(min(ui.Width(e.Body), r.W)), y, e.Body, f.Style(ui.TextMuted, 0), r.W)
		y++
	}
	if e.Hint.Key != "" {
		DrawHint(f, center(e.Hint.width(ChipKeys)), y+1, e.Hint)
	}
}

// Progress draws a thin bar across w cells at frac, 0 to 1, in tone, with a
// half cell at the edge of the fill.
func Progress(f *ui.Frame, x, y, w int, frac float64, tone ui.Tone) {
	if w <= 0 {
		return
	}
	fill := f.Style(slotBar.Tone(tone), 0)
	track := f.Style(slotTrack, 0)
	frac = max(0, min(frac, 1))
	half := int(frac*float64(w)*2 + 0.5)
	full := min(half/2, w)
	fillRuneRow(f, x, x+full, y, f.Glyph.Thin, fill)
	rest := full
	if half%2 == 1 && full < w {
		f.Set(x+full, y, f.Glyph.Half, fill)
		rest = full + 1
	}
	fillRuneRow(f, x+rest, x+w, y, f.Glyph.Thin, track)
}

const sweep = 1400 * time.Millisecond

// Indeterminate draws a bar with a segment that sweeps across it, for work
// of unknown length started at start. It asks the clock for its next frame.
// With motion off the segment stays in the middle.
func Indeterminate(f *ui.Frame, x, y, w int, start time.Time, tone ui.Tone) {
	if w <= 0 {
		return
	}
	fill := f.Style(slotBar.Tone(tone), 0)
	track := f.Style(slotTrack, 0)
	seg := max(w/4, 2)
	t := 0.5
	if f.Motion != motion.Off {
		el := f.Now.Sub(start) % sweep
		t = motion.InOutCubic.At(float64(el) / float64(sweep))
		f.Wake(f.Now.Add(sweepNext(el, w+seg) - el))
	}
	pos := int(t*float64(w+seg)) - seg
	lo := min(max(pos, 0), w)
	hi := min(max(pos+seg, 0), w)
	fillRuneRow(f, x, x+lo, y, f.Glyph.Thin, track)
	fillRuneRow(f, x+lo, x+hi, y, f.Glyph.Thin, fill)
	fillRuneRow(f, x+hi, x+w, y, f.Glyph.Thin, track)
}

func sweepNext(el time.Duration, n int) time.Duration {
	if el < 0 {
		return 0
	}
	cell := func(d time.Duration) int {
		return int(motion.InOutCubic.At(float64(d)/float64(sweep)) * float64(n))
	}
	c := cell(el)
	lo, hi := el, sweep
	for hi-lo > time.Millisecond {
		mid := lo + (hi-lo)/2
		if cell(mid) == c {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}

const spinnerFrame = 100 * time.Millisecond

// Spinner draws a spinner that started at start, in tone. It asks the clock
// for its next frame only while it draws, so a hidden spinner costs nothing.
// With motion off it draws a still mark.
func Spinner(f *ui.Frame, x, y int, start time.Time, tone ui.Tone) {
	st := f.Style(slotSpinner.Tone(tone), 0)
	frames := f.Glyph.Spinner
	if f.Motion == motion.Off || len(frames) == 0 {
		f.Set(x, y, f.Glyph.Dot, st)
		return
	}
	el := max(f.Now.Sub(start), 0)
	k := int(el / spinnerFrame)
	f.Set(x, y, frames[k%len(frames)], st)
	step := spinnerFrame
	if f.Clock.Unfocused {
		step = 2 * spinnerFrame
	}
	next := start.Add(time.Duration(k+1) * spinnerFrame)
	if step > spinnerFrame {
		next = start.Add(time.Duration(k+2) * spinnerFrame)
	}
	f.Wake(next)
}
