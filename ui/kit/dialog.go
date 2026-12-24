package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	dialogTitle = ui.DefineSlot("dialog.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	dialogBody  = ui.DefineSlot("dialog.body", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	dialogHint  = ui.DefineSlot("dialog.hint", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	dialogTab   = ui.DefineSlot("dialog.title.tab", ui.Spec{Bg: ui.Up, Fg: ui.Muted})
	dialogQuiet = ui.DefineSlot("dialog.title.quiet", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	dialogLoud  = ui.DefineSlot("dialog.title.accent", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent, Attrs: cell.Bold})
)

const dialogLines = 8

// DialogButton is one action of a dialog.
type DialogButton struct {
	Label string
	Kind  ButtonKind
}

// Dialog is a modal: a raised surface over a dim and desaturated scrim. It
// keeps focus inside itself. Tab moves through the body fields and then the
// buttons. Enter runs the focused button, or the default one while a body
// field has focus. Esc, or a click on the scrim when Dismissable is set,
// dismisses it.
//
// The body is the caller's: Body draws it, and Fields says how many
// focusable fields it has. While Focus is below Fields, field Focus has the
// keyboard, and the caller sends it keys before Update.
type Dialog struct {
	Overlay
	// ID is the hit id of the dialog. Its buttons take the ids after it.
	ID hit.ID
	// Title is the bold first line.
	Title string
	// Text is a muted paragraph under the title. It wraps to the width, and
	// the person can select it with the mouse and copy it with ctrl+c.
	Text string
	// Body draws the body in r, with the dialog's ground set.
	Body func(f *ui.Frame, r cell.Rect)
	// BodyH is the height of the body in rows.
	BodyH int
	// Fields is the number of focusable fields the body has.
	Fields int
	// Actions are the buttons, drawn right-aligned in this order.
	Actions []DialogButton
	// Default is the button Enter runs from a body field.
	Default int
	// Hint is faint text left of the buttons, such as "↵ start".
	Hint string
	// Width is the outer width. Zero means 56.
	Width int
	// Dismissable lets a click on the scrim dismiss the dialog.
	Dismissable bool
	// Hosted leaves the scrim and the drop shadow to the host. Set it when
	// the host shades the cells under the frame itself.
	Hosted bool
	// Focus is the focused field, then button: 0 to Fields+len(Actions)-1.
	Focus int

	rect  cell.Rect
	btns  [4]cell.Rect
	text  TextView
	textR cell.Rect
	nline int
	fd    fader
}

func (d *Dialog) title(f *ui.Frame, r cell.Rect, x, y, room int) {
	switch f.Look.Title {
	case token.TitleTab:
		st := f.Style(dialogTab, 0)
		n := min(ui.Width(d.Title), max(room-2, 0))
		f.Fill(cell.Rect{X: x - 1, Y: y, W: n + 2, H: 1}, st)
		f.TextCut(x, y, d.Title, st, n)
	case token.TitleEdge, token.TitlePlain:
		f.TextCut(x, y, d.Title, f.Style(dialogQuiet, 0), room)
	case token.TitleAccent:
		f.TextCut(x, y, d.Title, f.Style(dialogLoud, 0), room)
	default:
		f.TextCut(x, y, d.Title, f.Style(dialogTitle, 0), room)
	}
}

// Rect is where the dialog drew last.
func (d *Dialog) Rect() cell.Rect { return d.rect }

// Update handles one event. Activate carries the index of the button; Dismiss
// asks the caller to close the dialog; Copy carries the selected text for
// ctrl+c.
func (d *Dialog) Update(ev ui.Event) ui.Action {
	if !d.IsOpen() {
		return ui.Action{}
	}
	n := d.Fields + len(d.Actions)
	switch ev.Kind {
	case ui.KeyEvent:
		if _, _, sel := d.text.Selection(); sel {
			if a := d.text.Update(ev); a.Kind == ui.Copy {
				return a
			}
		}
		switch ev.Key {
		case "tab", "right":
			if ev.Key == "right" && d.Focus < d.Fields {
				return ui.Action{}
			}
			if n > 0 {
				d.Focus = (d.Focus + 1) % n
			}
			return ui.Action{Kind: ui.Handled}
		case "shift+tab", "left":
			if ev.Key == "left" && d.Focus < d.Fields {
				return ui.Action{}
			}
			if n > 0 {
				d.Focus = (d.Focus + n - 1) % n
			}
			return ui.Action{Kind: ui.Handled}
		case "enter":
			if len(d.Actions) == 0 {
				return ui.Action{Kind: ui.Handled}
			}
			i := d.Default
			if d.Focus >= d.Fields {
				i = d.Focus - d.Fields
			}
			return ui.Action{Kind: ui.Activate, Index: i, Text: d.Actions[i].Label}
		case "esc":
			return ui.Action{Kind: ui.Dismiss}
		}
		return ui.Action{Kind: ui.Handled}
	case ui.MouseEvent:
		m := ev.Mouse
		if d.nline > 0 && d.text.Update(ev).Used() {
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{Kind: ui.Handled}
		}
		for i := range min(len(d.Actions), len(d.btns)) {
			if inside(d.btns[i], m.X, m.Y) {
				d.Focus = d.Fields + i
				return ui.Action{Kind: ui.Activate, Index: i, Text: d.Actions[i].Label}
			}
		}
		if !inside(d.rect, m.X, m.Y) && d.Dismissable {
			return ui.Action{Kind: ui.Dismiss}
		}
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (d *Dialog) wrap(w int) {
	if d.text.Value() != d.Text {
		d.text.Words = behavior.WordSpace
		d.text.Slot = dialogBody
		d.text.SetValue(d.Text)
	}
	d.nline = 0
	if d.Text != "" {
		d.nline = min(d.text.Rows(w), dialogLines)
	}
}

// Draw draws the scrim over screen and the dialog centred on it.
func (d *Dialog) Draw(f *ui.Frame, screen cell.Rect) {
	if !d.Visible(f.Now) {
		return
	}
	m := d.frame(f)
	w := d.Width
	if w == 0 {
		w = 56
	}
	w = min(w, screen.W-4)
	inner := w - 6
	d.wrap(inner)
	edge := f.Look.Title == token.TitleEdge && f.Look.Framed() && !f.Flat()
	h := 1 + 1 + 1 + d.BodyH + 2 + 1
	if edge {
		h -= 2
	}
	if d.nline > 0 {
		h += d.nline + 1
	}
	if d.BodyH == 0 {
		h--
	}
	r := cell.Rect{X: screen.X + (screen.W-w)/2, Y: screen.Y + max((screen.H-h)/2-1, 1), W: w, H: h}
	r.Y += rise(m)
	d.rect = r
	faded := d.fd.begin(f, screen, m.Alpha)
	if !d.Hosted {
		f.Scrim(screen)
	}
	f.Region(hit.Region{Rect: screen, ID: d.ID, Kind: hit.Area})
	if f.Hits != nil {
		f.Hits.Trap(d.ID)
	}
	prev := raise(f, r, !d.Hosted)
	x := r.X + 3
	y := r.Y + 1
	if !edge {
		d.title(f, r, x, y, inner-6)
		if HintLookOf(f) == TextKeys {
			f.TextR(r.X+r.W-3, y, "esc", f.Style(slotHintKey, 0))
		} else {
			Kbd(f, r.X+r.W-3-KbdWidth("esc"), y, "esc")
		}
		y += 2
	}
	if d.nline > 0 {
		d.textR = cell.Rect{X: x, Y: y, W: inner, H: d.nline}
		d.text.Draw(f, d.textR, 0)
		y += d.nline + 1
	}
	if d.Body != nil && d.BodyH > 0 {
		d.Body(f, cell.Rect{X: x, Y: y, W: inner, H: d.BodyH})
	}
	by := r.Y + r.H - 2
	bx := r.X + r.W - 3
	for i := len(d.Actions) - 1; i >= 0; i-- {
		a := d.Actions[i]
		bw := ButtonWidth(a.Label)
		bx -= bw
		var st token.State
		if d.Focus == d.Fields+i {
			st = token.Focused
		}
		if f.Hovered(d.ID.Sub(i)) {
			st |= token.Hover
		}
		Button(f, bx, by, a.Label, a.Kind, st)
		if i < len(d.btns) {
			d.btns[i] = cell.Rect{X: bx, Y: by, W: bw, H: 1}
			f.Region(hit.Region{Rect: d.btns[i], ID: d.ID.Sub(i), Kind: hit.Button, Cursor: hit.CursorPointer, Focusable: true, Index: i})
		}
		bx -= 2
	}
	if d.Hint != "" {
		f.TextCut(x, by, d.Hint, f.Style(dialogHint, 0), max(bx-x, 0))
	}
	f.Restore(prev)
	if edge {
		g := f.On(floatGround(f.Look), 0)
		f.TextCut(x-1, r.Y-1, " "+d.Title+" ", f.Style(dialogQuiet, 0), inner-8)
		f.TextR(r.X+r.W-2, r.Y-1, " esc ", f.Style(slotHintKey, 0))
		f.Restore(g)
	}
	if faded {
		d.fd.end(f, m.Alpha)
	}
}

// Open shows the dialog from now.
func (x *Dialog) Open(now time.Time) { x.open(now, motion.DialogSpan) }
