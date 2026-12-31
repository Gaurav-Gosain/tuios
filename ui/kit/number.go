package kit

import (
	"math"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	numberField    = ui.DefineSlot("number.field", ui.Spec{Bg: ui.Down, Fg: ui.Ink})
	numberStep     = ui.DefineSlot("number.step", ui.Spec{Bg: ui.Down, Fg: ui.Muted})
	numberHover    = ui.DefineSlot("number.step.hover", ui.Spec{Bg: ui.Down, Fg: ui.Ink, Attrs: cell.Bold})
	numberOff      = ui.DefineSlot("number.step.disabled", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
	numberRoll     = ui.DefineSlot("number.roll", ui.Spec{Bg: ui.Down, Fg: ui.Muted})
	numberBad      = ui.DefineSlot("number.invalid", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Danger})
	numberCaret    = ui.DefineSlot("number.caret", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Accent})
	numberMinus    = '−'
	numberPlus     = '+'
	numberRollTime = 360 * time.Millisecond
)

// NumberInput is a field for a number with a minus and a plus button.
// Up and down, or the buttons, step the value. Digits type a new value,
// enter takes it and esc drops it. A value out of range or not a number
// shakes the field and keeps the old value. When the value steps, the
// digits that change roll to their new place, like an odometer.
type NumberInput struct {
	// ID is the hit id of the field. The buttons take ids under it.
	ID hit.ID
	// Value is the number. Min and Max bound it; Max at or below Min
	// leaves it unbounded.
	Value, Min, Max float64
	// Step is the move of one press. Zero means 1.
	Step float64
	// Decimals is how many digits show after the point.
	Decimals int
	// Unit is drawn faint after the number, such as "ms".
	Unit string
	// Focused draws the focus mark. Disabled draws the field faint and
	// ignores input.
	Focused, Disabled bool
	// Name is the ref an agent reads the field by.
	Name string

	typing   bool
	typed    []byte
	from     string
	roll     motion.Tween
	shake    motion.Tween
	shakeNow bool
	rect     cell.Rect
	minus    cell.Rect
	plus     cell.Rect
	last     time.Time
	fmtOK    bool
	fmtVal   float64
	fmtDec   int
	fmtStr   string
}

// Width is the width the field needs for its widest value. Draw uses the
// width of the rect it gets.
func (n *NumberInput) Width() int {
	w := max(len(n.format(n.Min)), len(n.format(n.Max)), len(n.format(n.Value)), 4)
	if n.Unit != "" {
		w += ui.Width(n.Unit) + 1
	}
	return w + 10
}

func (n *NumberInput) bounded() bool { return n.Max > n.Min }

func (n *NumberInput) step() float64 {
	if n.Step > 0 {
		return n.Step
	}
	return 1
}

func (n *NumberInput) format(v float64) string {
	if n.fmtOK && n.fmtVal == v && n.fmtDec == n.Decimals {
		return n.fmtStr
	}
	s := strconv.FormatFloat(v, 'f', n.Decimals, 64)
	if v == n.Value {
		n.fmtOK, n.fmtVal, n.fmtDec, n.fmtStr = true, v, n.Decimals, s
	}
	return s
}

func (n *NumberInput) ok(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && (!n.bounded() || v >= n.Min && v <= n.Max)
}

func (n *NumberInput) set(v float64) ui.Action {
	if n.bounded() {
		v = min(max(v, n.Min), n.Max)
	}
	p := math.Pow(10, float64(n.Decimals))
	v = math.Round(v*p) / p
	if v == n.Value {
		return ui.Action{Kind: ui.Handled}
	}
	n.from = n.format(n.Value)
	n.Value = v
	n.roll = motion.Tween{From: 0, To: 1, Start: n.last, Dur: numberRollTime}
	return ui.Action{Kind: ui.Change, Text: n.format(v)}
}

// Rect is where the field drew last.
func (n *NumberInput) Rect() cell.Rect { return n.rect }

// Reject shakes the field, as a value it cannot take does.
func (n *NumberInput) Reject() { n.shakeNow = true }

func (n *NumberInput) commit() ui.Action {
	n.typing = false
	s := string(n.typed)
	n.typed = n.typed[:0]
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || !n.ok(v) {
		n.Reject()
		return ui.Action{Kind: ui.Handled}
	}
	if a := n.set(v); a.Kind == ui.Change {
		n.roll = motion.Tween{}
		return a
	}
	return ui.Action{Kind: ui.Handled}
}

// Update handles one event. Change carries the new value in Text.
func (n *NumberInput) Update(ev ui.Event) ui.Action {
	if n.Disabled {
		return ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		if n.typing {
			switch ev.Key {
			case "enter", "tab":
				return n.commit()
			case "esc":
				n.typing = false
				n.typed = n.typed[:0]
				return ui.Action{Kind: ui.Handled}
			case "backspace":
				if len(n.typed) > 0 {
					n.typed = n.typed[:len(n.typed)-1]
				}
				return ui.Action{Kind: ui.Handled}
			}
		}
		switch ev.Key {
		case "up", "k", "+", "=":
			return n.stepBy(1)
		case "down", "j", "-":
			if ev.Key == "-" && n.typing {
				break
			}
			return n.stepBy(-1)
		case "pgup":
			return n.stepBy(10)
		case "pgdown":
			return n.stepBy(-10)
		case "home":
			if n.bounded() {
				return n.set(n.Min)
			}
		case "end":
			if n.bounded() {
				return n.set(n.Max)
			}
		}
		if len(ev.Text) == 1 && (ev.Text[0] >= '0' && ev.Text[0] <= '9' || ev.Text[0] == '.' || ev.Text[0] == '-') && len(n.typed) < 24 {
			if !n.typing {
				n.typing = true
				n.typed = n.typed[:0]
			}
			n.typed = append(n.typed, ev.Text[0])
			return ui.Action{Kind: ui.Handled}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action == ui.Press && m.Button == ui.Left {
			switch {
			case inside(n.minus, m.X, m.Y):
				return n.stepBy(-1)
			case inside(n.plus, m.X, m.Y):
				return n.stepBy(1)
			case inside(n.rect, m.X, m.Y):
				return ui.Action{Kind: ui.Handled}
			}
		}
		if m.Action == ui.Wheel && inside(n.rect, m.X, m.Y) {
			switch m.Button {
			case ui.WheelUp:
				return n.stepBy(1)
			case ui.WheelDown:
				return n.stepBy(-1)
			}
		}
	}
	return ui.Action{}
}

func (n *NumberInput) stepBy(k float64) ui.Action {
	if n.typing {
		n.typing = false
		n.typed = n.typed[:0]
	}
	v := n.Value + k*n.step()
	if n.bounded() && (v < n.Min && n.Value <= n.Min || v > n.Max && n.Value >= n.Max) {
		n.Reject()
		return ui.Action{Kind: ui.Handled}
	}
	return n.set(v)
}

// Draw draws the field on the first row of r.
func (n *NumberInput) Draw(f *ui.Frame, r cell.Rect) {
	n.last = f.Now
	r = cell.Rect{X: r.X + n.shakeOffset(f), Y: r.Y, W: max(r.W, 10), H: 1}
	n.rect = r
	var st token.State
	if n.Disabled {
		st = token.Disabled
	}
	f.Region(hit.Region{Rect: r, ID: n.ID, Kind: hit.Text, Cursor: hit.CursorText, Focusable: !n.Disabled})
	f.Fill(r, f.Style(numberField, st))
	if f.Flat() {
		f.Set(r.X, r.Y, '[', f.Style(numberStep, 0))
		f.Set(r.X+r.W-1, r.Y, ']', f.Style(numberStep, 0))
	} else if framedField(f) {
		fieldBox(f, r, false)
	} else {
		f.Lips(r, f.Well(f.G))
	}
	n.minus = cell.Rect{X: r.X + 1, Y: r.Y, W: 3, H: 1}
	n.plus = cell.Rect{X: r.X + r.W - 4, Y: r.Y, W: 3, H: 1}
	minus := numberMinus
	if f.Glyph == &ui.ASCIIGlyphs {
		minus = '-'
	}
	n.button(f, n.minus, minus, 0, n.bounded() && n.Value <= n.Min)
	n.button(f, n.plus, numberPlus, 1, n.bounded() && n.Value >= n.Max)
	text := n.format(n.Value)
	if n.typing {
		text = string(n.typed)
	}
	inner := cell.Rect{X: n.minus.X + 4, Y: r.Y, W: n.plus.X - n.minus.X - 5, H: 1}
	tw := ui.Width(text)
	if n.Unit != "" {
		tw += 1 + ui.Width(n.Unit)
	}
	x := inner.X + max(0, inner.W-tw)
	ts := f.Style(numberField, st)
	if n.typing {
		if v, err := strconv.ParseFloat(text, 64); err != nil && text != "" && text != "-" || err == nil && !n.ok(v) {
			ts = f.Style(numberBad, 0)
		}
	}
	end := n.drawDigits(f, x, r.Y, text, ts, st)
	if n.typing && n.Focused {
		f.Set(end, r.Y, f.Glyph.Caret, f.Style(numberCaret, 0))
		end++
	}
	if n.Unit != "" {
		f.Text(end+1, r.Y, n.Unit, f.Style(numberRoll, 0), inner.X+inner.W-end-1)
	}
	if n.Focused && !n.Disabled && !n.typing {
		focusRing(f, cell.Rect{X: x, Y: r.Y, W: ui.Width(text), H: 1})
	}
	if f.Reporting() {
		nd := ui.Node{ID: n.ID, Name: n.Name, Kind: "number", Label: n.Name, Value: n.format(n.Value), Rect: r, Acts: ui.CanType | ui.CanSelect, Cursor: -1, Prev: "down", Next: "up"}
		if n.Focused {
			nd.Flags |= ui.NodeFocused
		}
		if n.Disabled {
			nd.Flags |= ui.NodeDisabled
			nd.Acts = 0
		}
		f.Report(&nd)
	}
}

func (n *NumberInput) button(f *ui.Frame, r cell.Rect, g rune, sub int, off bool) {
	id := n.ID.Sub(sub)
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: sub})
	s := numberStep
	switch {
	case off || n.Disabled:
		s = numberOff
	case f.Hovered(id):
		s = numberHover
	}
	f.Set(r.X+1, r.Y, g, f.Style(s, 0))
}

func (n *NumberInput) drawDigits(f *ui.Frame, x, y int, text string, ts uint16, st token.State) int {
	rolling := !n.typing && n.roll.Dur > 0 && !n.roll.Done(f.Now) && f.Motion == motion.Full
	if !rolling {
		return x + f.Text(x, y, text, ts, len(text))
	}
	from := n.from
	if len(from) != len(text) {
		return x + f.Text(x, y, text, ts, len(text))
	}
	p := n.roll.Progress(f.Now)
	steps := 0
	for i := range len(text) {
		a, b := from[i], text[i]
		if a == b || !isDigit(a) || !isDigit(b) {
			f.Set(x+i, y, rune(b), ts)
			continue
		}
		up := n.Value > n.parse(n.from)
		d := int(b) - int(a)
		if up && d < 0 {
			d += 10
		} else if !up && d > 0 {
			d -= 10
		}
		k := int(math.Round(p * float64(d)))
		c := byte((int(a-'0')+k+20)%10) + '0'
		s := ts
		if c != b {
			s = f.Style(numberRoll, st)
		}
		f.Set(x+i, y, rune(c), s)
		steps = max(steps, abs(d))
	}
	if steps > 0 {
		next := n.roll.Start.Add(time.Duration(float64(n.roll.Dur) * (math.Floor(p*float64(steps)) + 1) / float64(steps)))
		f.Wake(next)
	}
	return x + len(text)
}

func (n *NumberInput) parse(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

func (n *NumberInput) shakeOffset(f *ui.Frame) int {
	if n.shakeNow {
		n.shakeNow = false
		if f.Motion == motion.Full {
			n.shake = motion.Tween{From: 0, To: 1, Start: f.Now, Dur: motion.Slow}
		}
	}
	if n.shake.Dur == 0 || n.shake.Done(f.Now) {
		return 0
	}
	p := n.shake.Progress(f.Now)
	k := min(int(p*float64(len(shakeSteps))), len(shakeSteps)-1)
	if k < len(shakeSteps)-1 {
		f.Wake(n.shake.Start.Add(n.shake.Dur * time.Duration(k+1) / time.Duration(len(shakeSteps))))
	}
	return shakeSteps[k]
}
