package kit

import (
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func TestComboboxFiltersAndPicks(t *testing.T) {
	f := testFrame(40, 20, token.TrueColor)
	c := Combobox{Options: []string{"Go", "Rust", "OCaml", "Python"}, Value: -1}
	c.Draw(f, cell.Rect{X: 1, Y: 1, W: 20, H: 1})
	c.Update(ui.Event{Kind: ui.KeyEvent, Key: "o", Text: "o"})
	if !c.IsOpen() {
		t.Fatal("typing did not open the menu")
	}
	if len(c.match) != 3 || c.Options[c.match[0]] != "OCaml" {
		t.Fatalf("matches for o: %v, want OCaml first of 3", c.match)
	}
	a := c.Update(ui.Event{Kind: ui.KeyEvent, Key: "enter"})
	if a.Kind != ui.Change || a.Text != "OCaml" || c.Value != 2 {
		t.Fatalf("enter gave %+v with Value %d", a, c.Value)
	}
	if c.IsOpen() || c.in.Value() != "OCaml" {
		t.Fatalf("after a pick: open %v, text %q", c.IsOpen(), c.in.Value())
	}
}

func TestComboboxFiltersPaste(t *testing.T) {
	c := Combobox{Options: []string{"Go", "Rust"}, Value: -1}
	c.Draw(testFrame(40, 20, token.TrueColor), cell.Rect{X: 1, Y: 1, W: 20, H: 1})
	c.Update(ui.Click(3, 1))
	c.Update(ui.Event{Kind: ui.PasteEvent, Text: "Rus"})
	a := c.Update(ui.Key("enter"))
	if a.Kind != ui.Change || a.Text != "Rust" || c.Value != 1 {
		t.Fatalf("enter gave %+v with value %d", a, c.Value)
	}
}
