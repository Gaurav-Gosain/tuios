package editor

import (
	"strings"
	"testing"

	"tuios.dev/ui"
)

func tap(h interface{ Send(ui.Event) ui.Action }, x, y int) {
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Action: ui.Press, Button: ui.Left, Count: 1}})
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Action: ui.Release, Button: ui.Left, Count: 1}})
}

func TestGetThisNumberFrom(t *testing.T) {
	src := idea2(t, "shop")
	e, h := host(t, Options{Source: src}, 150, 44)
	click := func(s string) {
		t.Helper()
		x, y := at(t, h, s)
		tap(h, x+1, y)
	}
	shows := func(want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(h.Text(), s) {
				t.Fatalf("no %q in\n%s", s, h.Text())
			}
		}
	}
	click("Cups today")
	click(getFrom)
	shows("Now it is 128, a sample.", "8 rows", "4 rows")
	x, y := at(t, h, "8 rows")
	tap(h, x-10, y)
	shows("Use 83", "Keep 128", "A look, not used yet", "All added up: 83", "Samples too, for now")
	click("The biggest")
	shows("Use 18", "The biggest: 18")
	h.Press("esc")
	if string(e.Source()) != string(src) {
		t.Fatalf("a look changed the file:\n%s", e.Source())
	}
	h.Press("down")
	click("Undo")
	if string(e.Source()) != string(src) || e.doc.CanRedo() {
		t.Fatal("Undo does not end the look")
	}
	h.Press("down", "enter")
	shows("From the bars")
	valid(t, e.Source())
	linked := string(e.Source())
	if e.side != nil || !strings.Contains(linked, `value="{round(sum(state.cups_by_hour, 'cups'), 2)}"`) {
		t.Fatal(linked)
	}
	x, y = at(t, h, "10 am")
	tap(h, x, y-3)
	tap(h, x, y-3)
	h.Press("3", "2")
	shows("+14", "97")
	h.Press("enter", "esc")
	_, numbers := usesKey(e.doc.Root(), "cups_by_hour")
	if got := e.valueOf(e.doc.Root(), e.doc.Root().At(numbers[0])); got != "97" {
		t.Fatal(got)
	}
	h.Press("ctrl+d")
	if parts, _ := usesKey(e.doc.Root(), "cups_by_hour"); len(parts) != 1 {
		t.Fatal("a copy of the bars shares their rows")
	}
	h.Press("ctrl+z")
	click("Cups by hour")
	h.Press("delete")
	if s := string(e.Source()); strings.Contains(s, "state") || !strings.Contains(s, `value="97"`) {
		t.Fatalf("the number does not stay when its bars go:\n%s", s)
	}
	h.Press("ctrl+z", "ctrl+z", "ctrl+z")
	if string(e.Source()) != string(src) {
		t.Fatalf("undo leaves\n%s", e.Source())
	}
}
