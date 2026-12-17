package uitest_test

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
	"tuios.dev/ui/uitest"
)

var theme = token.MustDerive(token.Seeds{Ground: token.Hex("#000000"), Ink: token.Hex("#ffffff"), Accent: token.Hex("#6b50ff")}).Fit(token.TrueColor)

type cards struct {
	a, b  cell.Rect
	label string
}

func (c *cards) Update(ui.Event) ui.Action { return ui.Action{} }

func (c *cards) Draw(f *ui.Frame) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	for _, r := range []cell.Rect{c.a, c.b} {
		prev := kit.Card(f, r, token.Surface)
		f.Text(r.X+1, r.Y, c.label, f.Style(ui.TextInk, 0), 40)
		f.Restore(prev)
	}
}

func TestCheckFindsOverlapAndSpill(t *testing.T) {
	app := &cards{a: cell.Rect{X: 1, Y: 1, W: 10, H: 3}, b: cell.Rect{X: 13, Y: 1, W: 10, H: 3}, label: "short"}
	h := uitest.New(app, 30, 8, theme)
	if p := h.Check(); len(p) != 0 {
		t.Fatalf("a clean layout reports %v", p)
	}
	app.label = "a label far too long"
	h.Draw()
	p := h.Check()
	if len(p) != 2 || p[0].Kind != "spill" || p[0].A != app.a {
		t.Fatalf("got %v, want a spill from each card", p)
	}
	if got := h.Screen()[1]; strings.Contains(got, "long") || !strings.Contains(got, "a label") {
		t.Fatalf("the card does not clip its text: %q", got)
	}
	app.label = "x"
	app.b = cell.Rect{X: 1, Y: 5, W: 10, H: 2}
	h.Draw()
	if p := h.Check(); len(p) != 1 || p[0].Kind != "overlap" {
		t.Fatalf("lips on one row: got %v, want one overlap", p)
	}
	app.b = cell.Rect{X: 20, Y: 2, W: 20, H: 3}
	h.Draw()
	if p := h.Check(); len(p) != 1 || p[0].Kind != "spill" {
		t.Fatalf("a card past the edge: got %v, want one spill", p)
	}
}

type form struct {
	in   kit.Input
	said string
}

func (m *form) Update(ev ui.Event) ui.Action {
	a := m.in.Update(ev)
	if a.Kind == ui.Activate {
		m.said = "saved " + a.Text
	}
	return a
}

func (m *form) Draw(f *ui.Frame) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	m.in.Draw(f, cell.Rect{X: 2, Y: 1, W: 30, H: 1}, token.Focused)
	f.Text(2, 4, m.said, f.Style(ui.TextInk, 0), 30)
	kit.Spinner(f, 0, 6, uitest.Epoch, ui.Accent)
}

func TestHostDrivesAnApp(t *testing.T) {
	m := &form{in: kit.Input{ID: hit.Key("name"), Placeholder: "Name"}}
	h := uitest.New(m, 40, 8, theme)
	if _, _, ok := h.Find("Name"); !ok {
		t.Fatal("no placeholder on screen")
	}
	h.Type("tilly")
	h.Press("enter")
	if _, y, ok := h.Find("saved tilly"); !ok || y != 4 {
		t.Fatalf("enter did not save:\n%s", h.Text())
	}
	first := h.Cell(0, 6).Text
	if _, ok := h.Animating(); !ok {
		t.Fatal("a spinner asks for no frame")
	}
	h.Advance(250 * time.Millisecond)
	if h.Cell(0, 6).Text == first {
		t.Fatal("the clock moved and the spinner did not")
	}
	if _, ok := h.Part(hit.Key("name")); !ok {
		t.Fatal("the input has no region")
	}
	h.Resize(20, 8)
	if h.Frame.Buf.W != 20 {
		t.Fatal("resize")
	}
}
