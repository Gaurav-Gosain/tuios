package editor

import (
	"strings"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/uitest"
)

func putPart(t *testing.T, e *Editor, h *uitest.Host, name string) {
	t.Helper()
	for k, p := range parts {
		if p.name == name {
			e.carry(k, "")
			h.Press("enter")
			h.Draw()
			valid(t, e.Source())
			return
		}
	}
	t.Fatalf("no part %q", name)
}

func shop(w, h int, t *testing.T) (*Editor, *uitest.Host) {
	t.Helper()
	return host(t, Options{Source: idea2(t, "empty"), Wake: func() {},
		Make: &workshop{closed: make(chan struct{}, 9), mouse: make(chan ui.Mouse, 9)}}, w, h)
}

func TestToDoWithKeysOnly(t *testing.T) {
	e, h := shop(80, 24, t)
	h.Press("tab")
	for range parts {
		h.Press("up")
	}
	for _, p := range parts {
		if p.name == "Text box" {
			break
		}
		h.Press("down")
	}
	h.Press("enter", "enter")
	valid(t, e.Source())
	has(t, h, "To do", "Add", "Remove ticked", "F4", "F5", "F6")
	was := string(e.Source())
	h.Press("f5")
	h.Type("Buy milk")
	h.Press("enter")
	has(t, h, "Buy milk")
	h.Press("f5")
	if string(e.Source()) != was {
		t.Fatal("a try changed the app")
	}
}

func TestACopyHasItsOwnList(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "empty")}, 120, 44)
	putPart(t, e, h, "Text box")
	e.copy()
	h.Draw()
	valid(t, e.Source())
	if keys := keptKeys(e.doc.Root()); len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("the lists are %v in\n%s", keys, e.Source())
	}
	e.remove()
	h.Draw()
	valid(t, e.Source())
	if keys := keptKeys(e.doc.Root()); len(keys) != 1 {
		t.Fatalf("a list with no part stays: %v", keys)
	}
	h.Press("ctrl+z")
	if keys := keptKeys(e.doc.Root()); len(keys) != 2 {
		t.Fatalf("undo gives %v", keys)
	}
}

func TestEachButtonHasAKey(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		for _, name := range []string{"Number", "Bars", "List", "Table", "Button", "Text box", "Words", "Picture"} {
			e, h := shop(size[0], size[1], t)
			putPart(t, e, h, name)
			h.Press("f4")
			if !e.tour.on {
				t.Fatalf("%s: F4 does nothing", name)
			}
			list, seen := e.stops(), map[string]bool{}
			for range list {
				seen[list[e.tour.at].id] = true
				if h.Draw(); !strings.Contains(h.Text(), "›") || strings.Contains(h.Text(), "+›") {
					t.Errorf("%s at %v: nothing shows that %q is chosen", name, size, list[e.tour.at].id)
				}
				h.Press("right")
			}
			for _, x := range e.targets[e.barFrom:] {
				if x.do != nil && x.id != "add" && !seen[x.id] {
					t.Errorf("%s at %v: no key gets to %q", name, size, x.id)
				}
			}
			h.Press("esc", "f6")
			has(t, h, "Make my app", "Give it to a friend")
		}
	}
}

func TestTheSignStaysOutsideThePlus(t *testing.T) {
	e, h := shop(80, 24, t)
	putPart(t, e, h, "Bars")
	click(t, h, "Edit numbers")
	h.Press("f4")
	has(t, h, "›+ Add")
}

func TestToolbarCoversNothing(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {150, 47}} {
		for _, name := range []string{"Button", "Switch", "Checkbox", "Words", "Number", "Text box"} {
			e, h := host(t, Options{Source: idea2(t, "empty")}, size[0], size[1])
			for _, p := range []string{"List", name, "Bars"} {
				putPart(t, e, h, p)
			}
			e.sel = ""
			h.Draw()
			for _, u := range e.sc.units {
				e.sel = u.ptr
				h.Draw()
				frames := []cell.Rect{e.geo.pane}
				for _, o := range e.sc.units {
					if o.framed && o.ptr != u.ptr {
						frames = append(frames, e.onScreen(o.r))
					}
				}
				for _, b := range e.targets[e.barFrom:] {
					for _, f := range frames {
						if b.id != "add" && b.r.X < f.X+f.W && f.X < b.r.X+b.r.W && (b.r.Y == f.Y || b.r.Y == f.Y+f.H-1) {
							t.Fatalf("%s at %v: %s covers a border\n%s", name, size, b.id, h.Text())
						}
					}
				}
			}
		}
	}
}

func TestAnAppWithNoNumbersAsksNothingAboutThem(t *testing.T) {
	e, h := shop(80, 24, t)
	putPart(t, e, h, "Text box")
	h.Press("f6")
	has(t, h, "Give it to a friend", "Save a copy")
	if s := h.Text(); strings.Contains(s, "My own") || strings.Contains(s, "numbers") {
		t.Fatalf("the to-do app has no numbers:\n%s", s)
	}
}

func TestNewTextBoxKeepsAnExistingDraftKey(t *testing.T) {
	src := []byte(`<tml version="1" id="tuios-app" state='{"todo_new":"Invoice"}'><col><text>{state.todo_new}</text></col></tml>`)
	e, h := host(t, Options{Source: src}, 120, 44)
	putPart(t, e, h, "Text box")
	if got := string(stateOf(e.doc.Root()).vals["todo_new"]); got != `"Invoice"` {
		t.Fatalf("todo_new = %s", got)
	}
	if keys := keptKeys(e.doc.Root()); len(keys) != 1 || keys[0] == "todo" {
		t.Fatalf("keys = %v", keys)
	}
}
