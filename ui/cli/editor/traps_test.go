package editor

import (
	"strings"
	"testing"

	"tuios.dev/ui"
	"tuios.dev/ui/uitest"
)

func shopAt(t *testing.T, w, h int) (*Editor, *uitest.Host) {
	t.Helper()
	return host(t, Options{Source: idea2(t, "shop"), Wake: func() {}}, w, h)
}

func choose(t *testing.T, e *Editor, h *uitest.Host, title string) {
	t.Helper()
	h.Draw()
	for _, u := range e.sc.units {
		if n := e.doc.Root().At(u.ptr); n.AttrString("title") == title || wordy(n) && wordsOf(n) == title {
			e.sel = u.ptr
			h.Draw()
			return
		}
	}
	t.Fatalf("no part %q", title)
}

func TestTypingReplacesTheOldWords(t *testing.T) {
	for _, c := range []struct {
		keys []string
		want string
	}{
		{nil, ">Hello, Sam<"},
		{[]string{"end"}, ">Good morning, MiaHello, Sam<"},
		{[]string{"right"}, ">Good morning, MiaHello, Sam<"},
		{[]string{"home"}, ">Hello, SamGood morning, Mia<"},
		{[]string{"left"}, ">Hello, SamGood morning, Mia<"},
	} {
		e, h := shopAt(t, 100, 30)
		choose(t, e, h, "Good morning, Mia")
		h.Press("enter")
		has(t, h, "Type new words")
		h.Press(c.keys...)
		h.Type("Hello, Sam")
		h.Press("enter")
		if !strings.Contains(string(e.Source()), c.want) {
			t.Errorf("after %v: no %q in\n%s", c.keys, c.want, e.Source())
		}
	}
	e, h := shopAt(t, 100, 30)
	choose(t, e, h, "Good morning, Mia")
	x, y := at(t, h, "morning, Mia")
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Release, x, y)
	h.Type("very ")
	h.Press("enter")
	if !strings.Contains(string(e.Source()), ">Good very morning, Mia<") {
		t.Errorf("a click does not put the cursor in:\n%s", e.Source())
	}
}

func TestEachPartTakesNewWords(t *testing.T) {
	for _, name := range []string{"Button", "Switch", "Checkbox", "Words", "Text box", "Picture"} {
		e, h := shop(100, 30, t)
		putPart(t, e, h, name)
		h.Press("enter")
		has(t, h, "Type new words")
		h.Type("Fresh")
		h.Press("enter")
		if s := string(e.Source()); !strings.Contains(s, ">Fresh<") && !strings.Contains(s, "\"Fresh\"") {
			t.Errorf("%s: the old words stay:\n%s", name, s)
		}
	}
}

func TestEnterEditsTheNumber(t *testing.T) {
	for _, name := range []string{"Number", "Level"} {
		for _, next := range []string{"enter", "tab"} {
			for _, size := range [][2]int{{80, 24}, {100, 30}, {150, 47}} {
				e, h := shop(size[0], size[1], t)
				putPart(t, e, h, name)
				has(t, h, "Edit number")
				h.Press("enter")
				has(t, h, "Type a new number")
				h.Type("25")
				h.Press(next)
				h.Type("Cups")
				h.Press("enter")
				if s := string(e.Source()); !strings.Contains(s, `value="25"`) || !strings.Contains(s, `title="Cups"`) {
					t.Errorf("%s with %s at %v:\n%s", name, next, size, s)
				}
				if e.typing != nil {
					t.Errorf("%s: the third Enter does not end it", name)
				}
			}
		}
	}
	e, h := shop(100, 30, t)
	putPart(t, e, h, "Number")
	click(t, h, "Edit number")
	h.Type("7")
	h.Press("esc")
	x, y := at(t, h, "─ Number")
	mouse(h, ui.Press, x+3, y)
	mouse(h, ui.Release, x+3, y)
	if e.typing == nil || !strings.HasSuffix(e.typing.id, " title") {
		t.Fatal("a click on the title does not edit it")
	}
}

func TestEnterOnRowsOpensTheRows(t *testing.T) {
	for _, name := range []string{"Bars", "Ring", "List", "Table"} {
		e, h := shop(100, 30, t)
		putPart(t, e, h, name)
		h.Press("enter")
		if e.grid == nil {
			t.Fatalf("%s: Enter does not open the rows", name)
		}
		h.Type("25")
		h.Press("enter", "esc")
		if s := string(e.Source()); !strings.Contains(s, "25") || !strings.Contains(s, `title="`+name+`"`) {
			t.Errorf("%s: the title took the number:\n%s", name, s)
		}
		h.Draw()
		e.actions(20, 5)
		h.Draw()
		click(t, h, "Change title")
		h.Type("Mine")
		h.Press("enter")
		if s := string(e.Source()); !strings.Contains(s, `title="Mine"`) {
			t.Errorf("%s: no way to the title:\n%s", name, s)
		}
	}
}

func TestUndoChoosesThePartThatChanged(t *testing.T) {
	e, h := shopAt(t, 100, 30)
	title := func() string { return e.doc.Root().At(e.sel).AttrString("title") }
	choose(t, e, h, "Good morning, Mia")
	h.Press("enter")
	h.Type("Hello")
	h.Press("enter")
	putPart(t, e, h, "Ring")
	h.Press("ctrl+z")
	if e.sel == "" {
		t.Fatal("undo of a new part leaves nothing chosen")
	}
	h.Press("f4")
	if e.stops()[e.tour.at].id == "undo" || len(e.targets[e.barFrom:]) == 0 {
		t.Fatal("F4 goes to the top bar")
	}
	h.Press("esc", "ctrl+y")
	if title() != "Ring" {
		t.Fatalf("redo chooses %q", e.sel)
	}
	h.Press("ctrl+z", "ctrl+z")
	if n := e.doc.Root().At(e.sel); wordsOf(n) != "Good morning, Mia" {
		t.Fatalf("undo chooses %q", e.sel)
	}
	h.Press("ctrl+y")
	if n := e.doc.Root().At(e.sel); wordsOf(n) != "Hello" {
		t.Fatalf("redo chooses %q", e.sel)
	}

	e, h = shop(100, 30, t)
	for _, name := range []string{"Number", "Bars", "Text box"} {
		putPart(t, e, h, name)
	}
	choose(t, e, h, "Bars")
	h.Press("delete")
	h.Press("ctrl+z")
	if title() != "Bars" {
		t.Fatalf("undo of a delete chooses %q", e.sel)
	}
	click(t, h, "Edit numbers")
	h.Type("25")
	h.Press("enter", "esc")
	choose(t, e, h, "Number")
	h.Press("ctrl+z")
	if title() != "Bars" {
		t.Fatalf("undo of a row chooses %q", e.sel)
	}
	h.Press("ctrl+y")
	if title() != "Bars" {
		t.Fatalf("redo of a row chooses %q", e.sel)
	}
}

func TestDeleteWithNothingChosenSaysSo(t *testing.T) {
	for _, key := range []string{"delete", "backspace", "enter", "space", "ctrl+d"} {
		e, h := shopAt(t, 100, 30)
		e.sel = ""
		was := string(e.Source())
		h.Press(key)
		has(t, h, "Choose a part first")
		if string(e.Source()) != was {
			t.Fatal("something changed")
		}
	}
}

func TestPartsBesideEachOtherHaveAGap(t *testing.T) {
	for _, p := range parts {
		for _, after := range []bool{false, true} {
			e, h := shopAt(t, 150, 47)
			h.Draw()
			choose(t, e, h, "Good morning, Mia")
			up, i := parentOf(e.sel)
			if after {
				i++
			}
			at, err := put(e.doc, p, e.sc.slot(e.sc.flow(up), i))
			if err != nil {
				t.Fatal(err)
			}
			e.sel = at
			e.changed(nil)
			h.Draw()
			valid(t, e.Source())
			kids := e.sc.flow(up).kids
			for j := 1; j < len(kids); j++ {
				if gap := kids[j].r.Min.X - kids[j-1].r.Max.X; gap < 1 {
					t.Errorf("%s, after %v: %d empty columns\n%s", p.name, after, gap, h.Text())
				}
			}
		}
	}
}
