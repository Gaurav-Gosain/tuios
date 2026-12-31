package term

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func slotPane(id string, focused *ui.Signal[bool]) slot.Pane {
	return slot.Pane{
		Pane: &store.Pane{ID: id, Title: ui.NewSignal(id), Dir: ui.NewSignal("~"),
			Agent: ui.NewSignal(""), Status: ui.NewSignal(proto.Status(""))},
		Session: &store.Session{ID: "s", Panes: ui.NewSignalFunc([]string{"a", "b"}, slices.Equal), Zoomed: ui.NewSignal("")},
		Focused: focused,
	}
}

// Typed text goes to the pane that has its session's focus, and follows the
// focus when it moves. A slot that ends frees its pane only when the pane
// left the daemon.
//
// Ways it can go wrong: text to the wrong pane, the focus not following,
// a pane freed on a session switch (stream and scrollback lost), a closed
// pane never freed.
func TestSlotFocusAndLifetime(t *testing.T) {
	loadLib(t)
	links := map[string]*fakeLink{"a": newFakeLink(), "b": newFakeLink()}
	gone := map[string]bool{}
	ps := NewPanes(client.Local{NoStart: true}, settings.Default(), nil)
	ps.Gone = func(id string) bool { return gone[id] }
	for id, l := range links {
		ps.Pane(id).open = func() (link, error) { return l, nil }
	}
	fa, fb := ui.NewSignal(true), ui.NewSignal(false)
	showA, showB := ui.NewSignal(true), ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			ui.Show(showA, func() { ps.Slot(slotPane("a", fa)) })
			ui.Show(showB, func() { ps.Slot(slotPane("b", fb)) })
		})
	}, 800, 300)
	tt.Frame()
	if !settle(tt, func() bool { return ps.Pane("a").State.Peek() == Live && ps.Pane("b").State.Peek() == Live }) {
		t.Fatal("the panes did not attach")
	}
	tt.Type("one")
	fa.Set(false)
	fb.Set(true)
	tt.Frame()
	tt.Type("two")
	settle(tt, func() bool { return links["b"].sent() == "two" })
	if a, b := links["a"].sent(), links["b"].sent(); a != "one" || b != "two" {
		t.Errorf("pane a got %q and pane b got %q, want \"one\" and \"two\"", a, b)
	}

	showA.Set(false)
	tt.Frame()
	if _, ok := ps.m["a"]; !ok {
		t.Error("a slot that ended freed a pane that is still in the daemon")
	}
	gone["b"] = true
	showB.Set(false)
	tt.Frame()
	if _, ok := ps.m["b"]; ok {
		t.Error("a pane that left the daemon was not freed")
	}
	ps.Forget("a")
}

// TestPanesResetReattachesSameID verifies that Reset closes every cached pane
// and clears multifocus state so reconnecting after a daemon restart mounts a
// fresh live stream for the same pane ID instead of showing the old ended pane.
func TestPanesResetReattachesSameID(t *testing.T) {
	loadLib(t)
	first := newFakeLink()
	second := newFakeLink()
	ps := NewPanes(client.Local{NoStart: true}, settings.Default(), nil)
	ps.Pane("a").open = func() (link, error) { return first, nil }
	ps.ToggleMultifocus("s", "a")
	fa := ui.NewSignal(true)
	show := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Show(show, func() { ps.Slot(slotPane("a", fa)) })
	}, 800, 300)
	tt.Frame()
	if !settle(tt, func() bool { return ps.Pane("a").State.Peek() == Live }) {
		t.Fatal("first pane did not attach")
	}
	oldPane := ps.Pane("a")
	show.Set(false)
	tt.Frame()
	ps.Reset()
	if len(ps.m) != 0 {
		t.Fatalf("Reset left %d panes cached", len(ps.m))
	}
	if ps.Multifocused("a") {
		t.Fatal("Reset did not clear multifocus state")
	}
	ps.Pane("a").open = func() (link, error) { return second, nil }
	if ps.Pane("a") == oldPane {
		t.Fatal("reconnecting returned the stale pane instance")
	}
	show.Set(true)
	tt.Frame()
	if !settle(tt, func() bool { return ps.Pane("a").State.Peek() == Live }) {
		t.Fatal("reconnected pane did not attach")
	}
	tt.Type("back")
	if !settle(tt, func() bool { return second.sent() == "back" }) {
		t.Fatalf("reconnected pane got %q, want %q", second.sent(), "back")
	}
	ps.Reset()
}
