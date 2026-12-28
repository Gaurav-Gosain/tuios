package phonetest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// Labels are the texts that the app made since WatchLabels.
type Labels struct {
	// Edge is the least room between a label and the edge of its button. A
	// button without a face of its own may have none.
	Edge float32

	made []label
}

type label struct {
	el   ui.Element
	text func() string
	line func() float32
}

// WatchLabels collects the texts of the app. Stop it when the app closes.
func WatchLabels() (seen *Labels, stop func()) {
	seen = &Labels{}
	phone.Drawn = func(el ui.Element, text func() string, line func() float32) {
		seen.made = append(seen.made, label{el, text, line})
	}
	return seen, func() { phone.Drawn = nil }
}

// slack is the part of a point that rounding takes.
const slack = 1

// rowHigh is the height from which a thing to press is a card with its own text,
// and not a button.
const rowHigh = 90

var pressed = []ui.AccessRole{ui.RoleButton, ui.RoleMenuButton, ui.RoleSwitch, ui.RoleTab, ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio}

// inside is the part of the width of b that lies over r.
func inside(b, r ui.Rect) float32 {
	return (min(b.X+b.W, r.X+r.W) - max(b.X, r.X)) / b.W
}

// inRow reports whether n follows another button of its height closely, as in a
// row of choices that scrolls.
func inRow(all []ui.AccessInfo, n ui.AccessInfo) bool {
	b := n.UnclippedBounds
	return slices.ContainsFunc(all, func(o ui.AccessInfo) bool {
		r := o.UnclippedBounds
		gap := b.X - r.X - r.W
		return o.Role == n.Role && gap >= 0 && gap <= 16 && r.Y == b.Y && r.H == b.H
	})
}

// natural is the width that el takes with all the room it wants.
func natural(el ui.Element) float32 {
	w, _ := el.MeasureWithin(1e4, 1e4)
	return w
}

// Faults says what is wrong with the buttons and the menus that show in a window
// of size win: one that the window or a menu cuts, and a label that is broken,
// cut, or at the edge of its button. What is cut at its left side is a part
// of a row that scrolls. Only a label that is the whole name of its button
// counts, because a row has more than one text and may cut them. A row as wide as
// the page may break its words, and a button may when the device shows large text. A text can be there
// two times, as on the page under a sheet: the one that fits its button counts.
func (l *Labels) Faults(tt *ui.Tester, win ui.Size, in ui.Insets, scale float32) []string {
	var out []string
	say := func(format string, args ...any) {
		if s := fmt.Sprintf(format, args...); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	var buttons []ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if b := n.UnclippedBounds; n.Role == ui.RoleHeading && !n.Offscreen && len(n.Name) > 2 && b.W > slack && b.H > b.W*max(1, scale) {
			say("the title %q is taller than wide: its words are broken", n.Name)
		}
		if !slices.Contains(pressed, n.Role) || n.Offscreen || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		buttons = append(buttons, n)
		if n.Bounds.W <= slack || n.Bounds.H <= slack {
			continue
		}
		all, menu := n.UnclippedBounds, slices.Contains(pressed[4:], n.Role)
		if n.Role == ui.RoleTab {
			continue
		}
		if all.X < -slack && all.X+all.W > 0 {
			continue
		}
		if n.Bounds.W < all.W-slack && inRow(buttons, n) {
			continue
		}
		if all.X+all.W > win.Width+slack {
			say("%q goes over the side of the screen: %.0f to %.0f", n.Name, all.X, all.X+all.W)
		} else if n.Bounds.W < all.W-slack && n.Bounds.X <= all.X+slack {
			say("%q is cut at its side", n.Name)
		}
		if menu && scale < 1.25 && (n.Bounds.H < all.H-slack || all.Y < in.Top-slack || all.Y+all.H > win.Height-in.Bottom+slack) {
			say("the menu with %q is taller than its room", n.Name)
		}
	}
	type seat struct {
		at    ui.AccessInfo
		label label
		box   ui.Rect
		over  float32
	}
	seats, order := map[string]seat{}, []string{}
	for _, t := range l.made {
		b, text := ui.Untrack(t.el.Bounds), ui.Untrack(t.text)
		if b.W <= 0 || b.H <= 0 || text == "" {
			continue
		}
		at, found := ui.AccessInfo{}, false
		for _, n := range buttons {
			mid, r := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}, n.UnclippedBounds
			if strings.Contains(n.Name+"\n"+n.Description, text) && inside(b, r) >= 0.6 && mid.X >= r.X && mid.X <= r.X+r.W && mid.Y >= r.Y && mid.Y <= r.Y+r.H && (!found || r.W*r.H < at.UnclippedBounds.W*at.UnclippedBounds.H) {
				at, found = n, true
			}
		}
		if !found {
			continue
		}
		r := at.UnclippedBounds
		over := max(0, r.X-b.X) + max(0, b.X+b.W-r.X-r.W) + max(0, r.Y-b.Y) + max(0, b.Y+b.H-r.Y-r.H)
		key := at.Name + "\n" + text
		was, ok := seats[key]
		if !ok {
			order = append(order, key)
		}
		if !ok || over < was.over {
			seats[key] = seat{at, t, b, over}
		}
	}
	for _, key := range order {
		at, t, b := seats[key].at, seats[key].label, seats[key].box
		r, lines := at.UnclippedBounds, b.H/max(1, ui.Untrack(t.line))
		if ui.Untrack(t.text) != at.Name {
			continue
		}
		row := r.W >= win.Width*0.6 || r.H > rowHigh*max(1, scale)
		edge := l.Edge
		if edge == 0 {
			edge = -slack
		}
		switch {
		case !row && ui.Untrack(t.el.Truncated().Get) && natural(t.el) > b.W+slack:
			say("the label %q of %q is cut", ui.Untrack(t.text), at.Name)
		case lines > 1.5 && !row && scale < 1.25:
			say("the label of %q breaks into %.0f lines", at.Name, lines)
		}
		if b.X < r.X+edge || b.X+b.W > r.X+r.W-edge || b.Y < r.Y+edge-slack || b.Y+b.H > r.Y+r.H-edge+slack {
			say("a label of %q touches the edge: %.0f,%.0f %.0fx%.0f in %.0f,%.0f %.0fx%.0f", at.Name, b.X, b.Y, b.W, b.H, r.X, r.Y, r.W, r.H)
		}
	}
	return out
}
