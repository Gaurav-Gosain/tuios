package editor

import (
	"strings"
	"testing"

	"tuios.dev/ui"
)

func TestEditNumbers(t *testing.T) {
	src := idea2(t, "shop")
	e, h := host(t, Options{Source: src}, 150, 44)
	x, y := at(t, h, "10 am")
	mouse(h, ui.Press, x, y-3)
	mouse(h, ui.Release, x, y-3)
	mouse(h, ui.Press, x, y-3)
	mouse(h, ui.Release, x, y-3)
	if e.grid == nil || e.grid.r != 3 || e.grid.c != 1 {
		t.Fatalf("a second click on a bar does not open its row:\n%s", h.Text())
	}
	has := func(want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(string(e.Source()), s) {
				t.Fatalf("no %s in\n%s\n%s", s, e.Source(), h.Text())
			}
		}
	}
	h.Press("3", "2")
	has(`{"time":"10 am","cups":32,"role":"error"}`)
	if s := h.Text(); !strings.Contains(s, "97") || !strings.Contains(s, "7 rows are samples") {
		t.Fatal(s)
	}
	h.Press("esc")
	if string(e.Source()) != string(src) {
		t.Fatalf("Esc does not give the old number back:\n%s", e.Source())
	}
	h.Press("3", "x", "enter")
	if e.grid.bad == "" || !strings.Contains(h.Text(), "Type a number here") {
		t.Fatal("letters are taken as a number")
	}
	h.Press("backspace", "enter")
	has(`"cups":3,`)
	if e.grid.r != 4 {
		t.Fatalf("Enter goes to row %d", e.grid.r)
	}
	h.Press("ctrl+z")
	if string(e.Source()) != string(src) {
		t.Fatalf("undo does not give the old file back:\n%s", e.Source())
	}
	h.Type("9007199254740993")
	h.Press("enter")
	has(`"time":"11 am","cups":9007199254740993}`)
	h.Press("ctrl+z")
	x, y = at(t, h, "+ Add a row")
	h.Click(x, y)
	h.Press("3", " ", "p", "m", "enter", "9", "enter", "4", " ", "p", "m", "enter", "1", ",", "2", "0", "0", "enter")
	has(`{"time":"3 pm","cups":9},{"time":"4 pm","cups":1200}]`)
	h.Press("up")
	x, y = at(t, h, "Remove row 10")
	h.Click(x, y)
	if strings.Contains(string(e.Source()), "4 pm") {
		t.Fatal("the row is still there")
	}
	x, y = at(t, h, "All mine")
	h.Click(x, y)
	h.Press("esc")
	if e.grid != nil {
		t.Fatal("Esc does not close the panel")
	}
	if n, _ := samplesIn(e.doc.Root(), e.doc.Root()); n != 7 {
		t.Fatalf("%d samples, want the 3 numbers and the 4 drinks", n)
	}
}

func TestEditLinesInAllSizes(t *testing.T) {
	for _, name := range []string{"garden", "computer", "quiz", "shop", "day"} {
		src := idea2(t, name)
		for _, size := range [][2]int{{40, 12}, {58, 20}, {80, 24}, {150, 44}} {
			e, h := host(t, Options{Source: src}, 150, 44)
			h.Resize(size[0], size[1])
			h.Draw()
			for _, u := range e.sc.units {
				if !e.hasRows(e.doc.Root().At(u.in)) {
					continue
				}
				e.sel = u.ptr
				e.openGrid(u.in, 0)
				h.Text()
				h.Press("7", "enter", "end", "enter", "8", "enter", "tab", "backspace", "esc", "ctrl+z", "ctrl+z")
				h.Text()
				h.Press("esc", "esc")
				if e.grid != nil {
					t.Fatalf("%s %v: the panel is still open", name, size)
				}
				if string(e.Source()) != string(src) {
					t.Fatalf("%s %v: undo leaves\n%s", name, size, e.Source())
				}
			}
		}
	}
}

func TestListPasteKeepsTemplateField(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "garden")}, 150, 44)
	click(t, h, "Water the mint")
	h.Paste("Name\nPlant basil\nPrune sage\n")
	if !e.pasting() {
		t.Fatal("The paste preview did not open.")
	}
	h.Press("enter", "esc")
	for _, label := range []string{"Plant basil", "Prune sage"} {
		if !strings.Contains(string(e.Source()), `"text":"`+label+`"`) {
			t.Fatalf("The list lost its text field. Got %s", e.Source())
		}
		at(t, h, label)
	}
}
