package kit

import (
	"strings"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func pressAt(x, y, count int) ui.Event {
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Press, Count: count}}
}

func moveTo(x, y int) ui.Event {
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Motion}}
}

func releaseAt(x, y int) ui.Event {
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Release}}
}

func TestTextViewSelectsAndCopies(t *testing.T) {
	f := textFrame(40, 6, token.TrueColor)
	v := NewTextView("first line of the log\nsecond line\nthird line")
	r := cell.Rect{X: 2, Y: 1, W: 30, H: 3}
	v.Draw(f, r, 0)
	if got := textRow(f, 1); got != "  first line of the log" {
		t.Fatalf("row 1: %q", got)
	}
	v.Update(pressAt(8, 1, 2))
	if got := v.SelectedText(); got != "line" {
		t.Fatalf("double click: %q", got)
	}
	v.Update(pressAt(4, 2, 3))
	v.Update(releaseAt(4, 2))
	if got := v.SelectedText(); got != "second line" {
		t.Fatalf("triple click: %q", got)
	}
	if a := v.Update(ui.Key("ctrl+c")); a.Kind != ui.Copy || a.Text != "second line" {
		t.Fatalf("ctrl+c: %+v", a)
	}
	v.Update(pressAt(2, 1, 1))
	v.Update(moveTo(7, 1))
	v.Update(moveTo(7, 3))
	v.Update(releaseAt(7, 3))
	if got := v.SelectedText(); got != "first line of the log\nsecond line\nthird" {
		t.Fatalf("drag: %q", got)
	}
	if a := v.Update(ui.Key("x")); a.Kind != ui.None || v.Value() != "first line of the log\nsecond line\nthird line" {
		t.Fatalf("typing into a text view: %+v %q", a, v.Value())
	}
	if a := v.Update(ui.Key("esc")); a.Kind != ui.Handled || v.SelectedText() != "" {
		t.Fatalf("esc keeps the selection: %+v", a)
	}
}

func TestTextViewDragPastTheEdgeScrolls(t *testing.T) {
	f := textFrame(30, 8, token.TrueColor)
	var b strings.Builder
	for i := range 12 {
		b.WriteString("row ")
		b.WriteByte(byte('a' + i))
		b.WriteByte('\n')
	}
	v := NewTextView(strings.TrimSuffix(b.String(), "\n"))
	r := cell.Rect{X: 0, Y: 1, W: 20, H: 4}
	v.Draw(f, r, 0)
	v.Update(pressAt(0, 1, 1))
	for range 3 {
		v.Update(moveTo(2, 6))
		v.Update(moveTo(3, 6))
	}
	if v.Top() != 6 {
		t.Fatalf("top after six motion events past the bottom: %d, want 6", v.Top())
	}
	v.Draw(f, r, 0)
	if got := textRow(f, 4); got != "row j" {
		t.Fatalf("last shown row: %q", got)
	}
	if !strings.HasPrefix(v.SelectedText(), "row a\n") || !strings.HasSuffix(v.SelectedText(), "row i\nrow") {
		t.Fatalf("selection follows the scroll: %q", v.SelectedText())
	}
}

func TestInputDragPastTheEdgeScrollsOneStep(t *testing.T) {
	f := textFrame(40, 4, token.TrueColor)
	in := Input{Cursor: ui.CursorDrawn}
	in.SetValue("a long branch name that does not fit in the field")
	in.SetCaret(0)
	r := cell.Rect{X: 2, Y: 1, W: 16, H: 1}
	in.Draw(f, r, token.Focused)
	tx := in.text.X
	in.Update(pressAt(tx, 1, 1))
	steps := 0
	for i := range 6 {
		in.Update(moveTo(30+i%2, 1))
		in.Draw(f, r, token.Focused)
		steps++
	}
	_, hi, ok := in.Selection()
	if !ok || hi >= len(in.Value()) || hi < in.text.W {
		t.Fatalf("after %d motion events past the right edge the selection ends at %d", steps, hi)
	}
	if in.off == 0 {
		t.Fatal("the field did not scroll")
	}
}

func TestMouseMotionDoesNotAllocate(t *testing.T) {
	f := textFrame(60, 12, token.TrueColor)
	v := NewTextView(strings.Repeat("words in a long log line that wraps\n", 30))
	ta := NewTextarea()
	ta.SetValue(strings.Repeat("a draft line that wraps on its own\n", 20))
	in := Input{}
	in.SetValue("a long branch name that does not fit in the field")
	v.Draw(f, cell.Rect{X: 0, Y: 0, W: 30, H: 5}, 0)
	ta.Draw(f, cell.Rect{X: 32, Y: 1, W: 24, H: 4}, 0)
	in.Draw(f, cell.Rect{X: 2, Y: 9, W: 20, H: 1}, 0)
	parts := []struct {
		name string
		u    interface{ Update(ui.Event) ui.Action }
		x, y int
	}{{"text view", v, 3, 1}, {"textarea", ta, 36, 2}, {"input", &in, 5, 9}}
	for _, p := range parts {
		p.u.Update(pressAt(p.x, p.y, 2))
		i := 0
		n := testing.AllocsPerRun(200, func() {
			i++
			p.u.Update(moveTo(p.x+i%7, p.y+i%3))
		})
		p.u.Update(releaseAt(p.x, p.y))
		if n != 0 {
			t.Errorf("%s: %.1f allocations per motion event", p.name, n)
		}
	}
}
