package behavior

import (
	"slices"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

func TestListSkipsHeaders(t *testing.T) {
	headers := map[int]bool{0: true, 3: true}
	l := List{Rect: cell.Rect{H: 4}, Skip: func(i int) bool { return headers[i] }}
	l.Jump(0, 8)
	if l.Cursor != 1 {
		t.Fatalf("Jump(0) = %d, want 1, past the header", l.Cursor)
	}
	l.Update(ui.Key("down"), 8)
	if a := l.Update(ui.Key("down"), 8); a.Kind != ui.Select || l.Cursor != 4 {
		t.Fatalf("down twice = %d %v, want 4 and Select", l.Cursor, a.Kind)
	}
	l.Update(ui.Key("end"), 8)
	if l.Cursor != 7 || l.Offset != 4 {
		t.Fatalf("end = cursor %d offset %d, want 7 and 4", l.Cursor, l.Offset)
	}
	if a := l.Update(ui.Key("down"), 8); a.Kind != ui.Handled {
		t.Fatalf("down at the end = %v, want Handled", a.Kind)
	}
	l.Update(ui.Key("home"), 8)
	if l.Cursor != 1 || l.Offset != 0 {
		t.Fatalf("home = %d offset %d", l.Cursor, l.Offset)
	}
}

func TestListTypeahead(t *testing.T) {
	names := []string{"build", "docs", "design-lib", "review"}
	l := List{Rect: cell.Rect{H: 4}, Label: func(i int) string { return names[i] }}
	l.Update(ui.Key("d"), 4)
	if l.Cursor != 1 {
		t.Fatalf("d = %d, want docs", l.Cursor)
	}
	l.Update(ui.Key("e"), 4)
	if l.Cursor != 2 {
		t.Fatalf("de = %d, want design-lib", l.Cursor)
	}
	if a := l.Update(ui.Key("j"), 4); a.Kind != ui.Handled || l.Cursor != 2 {
		t.Fatalf("with typeahead on, j is a letter: %v %d", a.Kind, l.Cursor)
	}
}

func TestListPointer(t *testing.T) {
	l := List{Rect: cell.Rect{X: 2, Y: 5, W: 20, H: 3}}
	if a := l.Update(ui.Click(4, 6), 10); a.Kind != ui.Select || l.Cursor != 1 {
		t.Fatalf("click = %v %d", a.Kind, l.Cursor)
	}
	dbl := ui.Click(4, 7)
	dbl.Mouse.Count = 2
	if a := l.Update(dbl, 10); a.Kind != ui.Activate || a.Index != 2 {
		t.Fatalf("double click = %+v", a)
	}
	wheel := ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 4, Y: 6, Action: ui.Wheel, Button: ui.WheelDown}}
	l.Update(wheel, 10)
	if l.Offset != 3 || l.Cursor != 2 {
		t.Fatalf("wheel = offset %d cursor %d, want the view to move and the cursor to stay", l.Offset, l.Cursor)
	}
	if a := l.Update(ui.Click(40, 6), 10); a.Used() {
		t.Fatal("a click outside the list was used")
	}
}

var labels = []string{
	"Pick a theme",
	"Preview the next theme",
	"Reset the theme of this window",
	"Copy the branch",
	"Theme: follow the terminal",
	"Toggle the sidebar",
}

func label(i int) string { return labels[i] }

func TestCollectionRanksWordsFirst(t *testing.T) {
	var c Collection
	c.Filter("theme", len(labels), label)
	if c.Len() != 4 {
		t.Fatalf("%d matches, want 4", c.Len())
	}
	if top := labels[c.At(0).Index]; top != "Theme: follow the terminal" {
		t.Fatalf("top match %q, want the label that starts with the word", top)
	}
	m := c.At(1)
	if pos := c.Positions(m); !slices.Equal(pos, []int{7, 8, 9, 10, 11}) || labels[m.Index] != "Pick a theme" {
		t.Fatalf("second match %q at %v", labels[m.Index], pos)
	}
}

func TestCollectionWords(t *testing.T) {
	var c Collection
	c.Filter("copy br", len(labels), label)
	if c.Len() != 1 || c.At(0).Index != 3 {
		t.Fatalf("matches %+v", c.Matches())
	}
	c.Filter("", len(labels), label)
	for i, m := range c.Matches() {
		if m.Index != i {
			t.Fatal("an empty query does not keep source order")
		}
	}
	c.Filter("zz", len(labels), label)
	if c.Len() != 0 {
		t.Fatal("zz matched")
	}
}

func TestWarmCollectionDoesNotAllocate(t *testing.T) {
	var c Collection
	run := func() { c.Filter("the te", len(labels), label) }
	run()
	if n := testing.AllocsPerRun(50, run); n != 0 {
		t.Fatalf("a warm Filter allocates %v times", n)
	}
}
