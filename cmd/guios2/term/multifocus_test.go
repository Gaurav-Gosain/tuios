package term

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// Text and keys typed in a multifocus pane reach the other members of its
// session, and no other pane. A key that ends the screensaver reaches no
// pane.
//
// Ways it can go wrong: typing not mirrored, a key mirrored twice or as
// text, a pane outside the set typed into, a waking key typed.
func TestMultifocusMirrorsTyping(t *testing.T) {
	loadLib(t)
	links := map[string]*fakeLink{"a": newFakeLink(), "b": newFakeLink(), "c": newFakeLink()}
	ps := NewPanes(client.Local{NoStart: true}, settings.Default(), nil)
	saver := false
	ps.Hooks.Wake = func() bool {
		was := saver
		saver = false
		return was
	}
	for id, l := range links {
		ps.Pane(id).open = func() (link, error) { return l, nil }
	}
	fa := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			ps.Slot(slotPane("a", fa))
			ps.Slot(slotPane("b", ui.NewSignal(false)))
			ps.Slot(slotPane("c", ui.NewSignal(false)))
		})
	}, 900, 300)
	tt.Frame()
	if !settle(tt, func() bool {
		return ps.Pane("a").State.Peek() == Live && ps.Pane("b").State.Peek() == Live && ps.Pane("c").State.Peek() == Live
	}) {
		t.Fatal("the panes did not attach")
	}
	ps.ToggleMultifocus("s", "a")
	ps.ToggleMultifocus("s", "b")
	saver = true
	tt.Type("z")
	tt.Type("ls")
	tt.Key(0, ui.KeyEnter)
	settle(tt, func() bool { return links["a"].sent() == "ls\r" && links["b"].sent() == "ls\r" })
	if a, b, c := links["a"].sent(), links["b"].sent(), links["c"].sent(); a != "ls\r" || b != "ls\r" || c != "" {
		t.Errorf("a got %q, b got %q, c got %q; want \"ls\\r\", \"ls\\r\" and nothing", a, b, c)
	}
	ps.ClearMultifocus()
	tt.Type("x")
	settle(tt, func() bool { return links["a"].sent() == "ls\rx" })
	if b := links["b"].sent(); b != "ls\r" {
		t.Errorf("b got %q after the set was cleared", b)
	}
	for id := range links {
		ps.Forget(id)
	}
}
