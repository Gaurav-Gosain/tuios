package behavior

import (
	"testing"
	"time"
)

func TestClicksCount(t *testing.T) {
	var c Clicks
	t0 := time.Unix(100, 0)
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	steps := []struct {
		x, y, at, want int
	}{
		{5, 2, 0, 1},
		{5, 2, 100, 2},
		{6, 2, 200, 3},
		{6, 2, 300, 1},
		{6, 2, 900, 1},
		{6, 3, 950, 1},
		{8, 3, 1000, 1},
		{8, 3, 1100, 2},
	}
	for i, s := range steps {
		if got := c.Press(s.x, s.y, ms(s.at), 0); got != s.want {
			t.Fatalf("press %d at %d,%d +%dms: count %d, want %d", i, s.x, s.y, s.at, got, s.want)
		}
	}
	if got := c.Press(8, 3, ms(1250), 100*time.Millisecond); got != 1 {
		t.Fatalf("a press past a short window counts %d, want 1", got)
	}
	c.Reset()
	if got := c.Press(8, 3, ms(1260), 0); got != 1 {
		t.Fatalf("after Reset the press counts %d, want 1", got)
	}
}

func TestDragSkipsTheCellOfThePress(t *testing.T) {
	var d Drag
	if d.Move(1, 1) {
		t.Fatal("a drag that is not held moved")
	}
	d.Press(4, 4)
	if d.Move(4, 4) {
		t.Fatal("motion on the cell of the press counts as a drag")
	}
	if !d.Move(5, 4) || !d.Move(4, 4) {
		t.Fatal("a drag that left the cell stops following the pointer")
	}
	if !d.Release() || d.Release() || d.Held {
		t.Fatal("Release reports the held drag once")
	}
}

func TestEdge(t *testing.T) {
	for _, c := range []struct{ v, want int }{{-1, -1}, {0, 0}, {9, 0}, {10, 1}, {40, 1}} {
		if got := Edge(c.v, 0, 10); got != c.want {
			t.Errorf("Edge(%d, 0, 10) = %d, want %d", c.v, got, c.want)
		}
	}
}

func TestDragGrowsByTheUnitOfTheClick(t *testing.T) {
	var e TextEdit
	e.SetValue("alpha beta gamma\nsecond line here\nthird")
	e.Click(0, 7, 2, false)
	if got := e.SelectedText(); got != "beta" {
		t.Fatalf("double click: %q", got)
	}
	e.Drag(0, 13)
	if got := e.SelectedText(); got != "beta gamma" {
		t.Fatalf("a word drag to the right: %q", got)
	}
	e.Drag(0, 1)
	if got := e.SelectedText(); got != "alpha beta" {
		t.Fatalf("a word drag to the left keeps the first word: %q", got)
	}
	e.Click(1, 3, 3, false)
	e.Drag(2, 1)
	if got := e.SelectedText(); got != "second line here\nthird" {
		t.Fatalf("a line drag down: %q", got)
	}
	e.Drag(0, 2)
	if got := e.SelectedText(); got != "alpha beta gamma\nsecond line here" {
		t.Fatalf("a line drag up keeps the first line: %q", got)
	}
	e.Click(0, 2, 1, false)
	e.Drag(0, 8)
	if got := e.SelectedText(); got != "pha be" {
		t.Fatalf("a character drag: %q", got)
	}
}

func TestTripleClickSelectsAOneLineField(t *testing.T) {
	e := TextEdit{SingleLine: true}
	e.SetValue("deploy the staging build")
	e.Click(0, 9, 3, false)
	if got := e.SelectedText(); got != "deploy the staging build" {
		t.Fatalf("triple click in a one-line field: %q", got)
	}
}

func TestReadOnlySelectsAndCopiesOnly(t *testing.T) {
	e := TextEdit{ReadOnly: true}
	e.SetValue("read me")
	for _, k := range []string{"x", "backspace", "ctrl+w", "ctrl+v", "ctrl+x", "enter", "ctrl+z"} {
		if r := e.Key(k, ""); r.Changed || r.Intent == IntentPaste || r.Intent == IntentCut {
			t.Fatalf("%s in a read-only text: %+v", k, r)
		}
	}
	if e.Insert("x") || e.Paste("x") || e.AddChip("c", "x") || e.Value() != "read me" {
		t.Fatalf("a read-only text changed: %q", e.Value())
	}
	e.Key("home", "")
	e.Key("shift+right", "")
	e.Key("shift+right", "")
	if r := e.Key("ctrl+c", ""); r.Intent != IntentCopy || e.Clip() != "re" {
		t.Fatalf("copy: %+v %q", r, e.Clip())
	}
	if r := e.Key("ctrl+a", ""); !r.Handled || e.SelectedText() != "read me" {
		t.Fatalf("select all: %+v %q", r, e.SelectedText())
	}
}
