package kit

import (
	"slices"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	tagChip     = ui.DefineSlot("tag", ui.Spec{Bg: ui.Up, Fg: ui.Ink})
	tagCap      = ui.DefineSlot("tag.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Up})
	tagRemove   = ui.DefineSlot("tag.remove", ui.Spec{Bg: ui.Up, Fg: ui.Faint})
	tagMarked   = ui.DefineSlot("tag.marked", ui.Spec{Bg: ui.Tint, Fg: ui.Text, Tone: ui.Danger})
	tagMarkCap  = ui.DefineSlot("tag.marked.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Tint, Tone: ui.Danger})
	tagFlat     = ui.DefineSlot("tag.flat", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	tagFlatMark = ui.DefineSlot("tag.flat.marked", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Reverse})
	tagMore     = ui.DefineSlot("tag.more", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
)

// TagInput is a field that holds a list of short values as chips, with a
// text field after them. Enter or a comma adds the typed text as a tag. A
// tag that is empty, already there, or fails Validate makes the field
// shake. Backspace in an empty field marks the last tag, and a second
// backspace removes it. A click on the mark of a chip removes that tag.
type TagInput struct {
	ID          hit.ID
	Tags        []string
	Placeholder string
	// Max is the most tags the field takes. Zero is no limit.
	Max int
	// Validate returns a message for a tag it refuses, or "".
	Validate func(string) string
	Focused  bool
	Disabled bool
	Name     string

	in     Input
	marked bool
	chips  []cell.Rect
	rect   cell.Rect
}

// SetDraft sets the uncommitted text and the caret's byte offset.
func (t *TagInput) SetDraft(text string, caret int) {
	t.in.SetValue(text)
	t.in.SetCaret(caret)
}

// Message is why the last tag was refused, or "".
func (t *TagInput) Message() string { return t.in.Message() }

func (t *TagInput) changed() ui.Action {
	return ui.Action{Kind: ui.Change, Text: strings.Join(t.Tags, ",")}
}

func (t *TagInput) add() ui.Action {
	v := strings.TrimSpace(t.in.Value())
	msg := ""
	switch {
	case v == "":
		msg = ""
	case slices.Contains(t.Tags, v):
		msg = v + " is already there."
	case t.Max > 0 && len(t.Tags) >= t.Max:
		msg = "Remove a tag to add another."
	case t.Validate != nil:
		msg = t.Validate(v)
	}
	if v == "" || msg != "" {
		t.in.message, t.in.touched, t.in.shakeNow = msg, msg != "", true
		return ui.Action{Kind: ui.Handled}
	}
	t.Tags = append(t.Tags, v)
	t.in.SetValue("")
	t.in.message = ""
	return t.changed()
}

// Remove takes out tag i.
func (t *TagInput) Remove(i int) {
	if i >= 0 && i < len(t.Tags) {
		t.Tags = slices.Delete(t.Tags, i, i+1)
	}
	t.marked = false
}

// Update handles one event. Change carries the tags, joined by commas, in
// Text.
func (t *TagInput) Update(ev ui.Event) ui.Action {
	if t.Disabled {
		return ui.Action{}
	}
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action == ui.Press && m.Button == ui.Left {
			for i, c := range t.chips {
				if c.W > 0 && m.Y == c.Y && m.X >= c.X+c.W-3 && m.X < c.X+c.W {
					t.Remove(i)
					return t.changed()
				}
			}
		}
		return t.in.Update(ev)
	}
	if ev.Kind != ui.KeyEvent {
		if ev.Kind == ui.PasteEvent {
			return t.in.Update(ev)
		}
		return ui.Action{}
	}
	switch {
	case ev.Is("enter") || ev.Text == ",":
		t.marked = false
		return t.add()
	case ev.Is("backspace") && t.in.Value() == "" && len(t.Tags) > 0:
		if t.marked {
			t.Remove(len(t.Tags) - 1)
			return t.changed()
		}
		t.marked = true
		return ui.Action{Kind: ui.Handled}
	case ev.Is("esc") && t.marked:
		t.marked = false
		return ui.Action{Kind: ui.Handled}
	}
	t.marked = false
	a := t.in.Update(ev)
	if a.Kind == ui.Activate {
		return ui.Action{Kind: ui.Handled}
	}
	return a
}

func tagWidth(s string) int { return ui.Width(s) + 4 }

// Draw draws the field on the top row of r: the chips that fit, newest
// last, then the text field. Chips that do not fit show as a +N count.
func (t *TagInput) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	t.rect = r
	var st token.State
	if t.Focused && !t.Disabled {
		st = token.Focused
	}
	t.in.SingleLine = true
	t.in.Placeholder = ""
	if len(t.Tags) == 0 {
		t.in.Placeholder = t.Placeholder
	}
	r.X += t.in.shakeOffset(f)
	g := f.Well(f.G)
	if f.Flat() || framedField(f) {
		t.in.flatFrame(f, r, st&token.Focused != 0)
	} else {
		f.LipsIn(r, g, 0)
	}
	prev := f.On(g, st&token.Disabled)
	f.FillSlot(r, slotInput, 0)
	room := r.W - 2 - 10
	first := len(t.Tags)
	used := 0
	for first > 0 && used+tagWidth(t.Tags[first-1])+1 <= room {
		used += tagWidth(t.Tags[first-1]) + 1
		first--
	}
	t.chips = t.chips[:0]
	for range t.Tags {
		t.chips = append(t.chips, cell.Rect{})
	}
	x := r.X + 1
	if first > 0 {
		x += f.Text(x, r.Y, plusText(first), f.Style(tagMore, 0), 4) + 1
	}
	for i := first; i < len(t.Tags); i++ {
		x = t.chip(f, x, r.Y, i) + 1
	}
	t.in.text = cell.Rect{X: x, Y: r.Y, W: max(r.X+r.W-1-x, 1), H: 1}
	t.in.drawText(f, t.in.text, st&token.Focused != 0)
	f.Restore(prev)
	if t.ID != 0 {
		f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Text, Cursor: hit.CursorText, Focusable: true})
	}
	if f.Reporting() {
		nd := ui.Node{ID: t.ID, Name: t.Name, Kind: "tags", Label: t.Name, Rect: r, Value: strings.Join(t.Tags, ","), Total: len(t.Tags)}
		if t.Focused {
			nd.Flags |= ui.NodeFocused
		}
		f.Report(&nd)
	}
}

func (t *TagInput) chip(f *ui.Frame, x, y, i int) int {
	s := t.Tags[i]
	w := tagWidth(s)
	t.chips[i] = cell.Rect{X: x, Y: y, W: w, H: 1}
	mark := t.marked && i == len(t.Tags)-1
	if f.Flat() || f.Glyph.CapL == ' ' {
		body := tagFlat
		if mark {
			body = tagFlatMark
		}
		st := f.Style(body, 0)
		f.Set(x, y, '[', st)
		n := f.Text(x+1, y, s, st, w-4)
		f.Set(x+1+n, y, ' ', st)
		f.Set(x+2+n, y, f.Glyph.Dismiss, st)
		f.Set(x+3+n, y, ']', st)
		return x + w
	}
	body, cp, rm := tagChip, tagCap, tagRemove
	if mark {
		body, cp, rm = tagMarked, tagMarkCap, tagMarked
	}
	f.Set(x, y, f.Glyph.CapL, f.Style(cp, 0))
	n := f.Text(x+1, y, s, f.Style(body, 0), w-4)
	f.Set(x+1+n, y, ' ', f.Style(body, 0))
	f.Set(x+2+n, y, f.Glyph.Dismiss, f.Style(rm, 0))
	f.Set(x+3+n, y, f.Glyph.CapR, f.Style(cp, 0))
	return x + w
}
