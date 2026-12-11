package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type fakeTray struct{ menus int }

func (f *fakeTray) SetTitle(string)            {}
func (f *fakeTray) SetIcon([]byte, bool) error { return nil }
func (f *fakeTray) SetMenu(*mygo.Menu)         { f.menus++ }
func (f *fakeTray) Dark() bool                 { return false }
func (f *fakeTray) Bounds() mygo.Rectangle     { return mygo.Rectangle{} }
func (f *fakeTray) Destroy()                   {}

// TestTrayInboxKeepsEachItemInItsSlot: on Linux the tray menu lists the
// Inbox items that need the person. A new menu makes libayatana register the
// icon again, and Xfce's Status Tray crashes as it rebuilds its D-Bus menu
// (#3074), so trayChanged gives the tray no new menu: it shows, hides and
// relabels the items the menu was made with. An item keeps its slot while
// it stays in the Inbox, and a slot that an item left is not given to
// another in the same refresh, so a click on a label the panel still shows
// cannot answer for another item. A click answers for the item its slot
// held when it was clicked, looked up again when the click is handled, and
// only with an answer that item still accepts.
func TestTrayInboxKeepsEachItemInItsSlot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the tray menu lists the Inbox on Linux only")
	}
	tray := &fakeTray{}
	a := &App{tray: tray}
	made := a.trayInboxItems()
	if len(made) != trayInboxSlots+2 {
		t.Fatalf("the menu has %d Inbox items, want %d slots, Open Inbox and a separator", len(made), trayInboxSlots)
	}
	ti := &a.pop.tray
	ask := func(id, name string, since int64, options ...string) daemonclient.AttentionItem {
		return daemonclient.AttentionItem{ID: id, Kind: daemonclient.AttentionApproval, Session: "s", Window: "w" + id,
			Name: name, Summary: "run the tests", RequestID: "r" + id, Options: options, Since: since}
	}
	slotOf := func(id string) *traySlot {
		for i := range ti.slots {
			if ti.slots[i].key == "i"+id {
				return &ti.slots[i]
			}
		}
		return nil
	}
	refresh := func(step string, items ...daemonclient.AttentionItem) {
		t.Helper()
		a.ck.items = items
		a.trayChanged()
		if tray.menus != 0 {
			t.Fatalf("%s: trayChanged gave the tray %d new menus, want none", step, tray.menus)
		}
		for i := range ti.slots {
			if ti.slots[i].item != made[i] {
				t.Fatalf("%s: slot %d holds another item: the menu was made again", step, i)
			}
		}
		shown := 0
		for i := range ti.slots {
			s := &ti.slots[i]
			if s.item.IsVisible() != (s.key != "") {
				t.Errorf("%s: slot %d shown %v, holds %q", step, i, s.item.IsVisible(), s.key)
			}
			if s.key != "" {
				shown++
			}
		}
		if want := min(len(items), trayInboxShown); shown != want {
			t.Errorf("%s: %d items shown, want %d", step, shown, want)
		}
		if ti.openInbox.IsVisible() != (shown > 0) || ti.sep.IsVisible() != (shown > 0) {
			t.Errorf("%s: Open Inbox shown %v, separator shown %v, want %v", step, ti.openInbox.IsVisible(), ti.sep.IsVisible(), shown > 0)
		}
	}
	shows := func(step, id, name string, allow, deny bool) *traySlot {
		t.Helper()
		s := slotOf(id)
		if s == nil {
			t.Fatalf("%s: no slot holds %s", step, name)
		}
		if !s.item.IsVisible() || !strings.HasPrefix(s.item.Label, name+": ") {
			t.Errorf("%s: the slot of %s shows %q (visible %v)", step, name, s.item.Label, s.item.IsVisible())
		}
		if s.allow.IsVisible() != allow || s.deny.IsVisible() != deny {
			t.Errorf("%s: %s: Allow shown %v, Deny shown %v, want %v and %v", step, name, s.allow.IsVisible(), s.deny.IsVisible(), allow, deny)
		}
		return s
	}
	answers := func(step string, s *traySlot, decision, want string) {
		t.Helper()
		e, ok := a.trayTarget(s.key, decision)
		got := ""
		if ok {
			got = e.item.ID
		}
		if got != want {
			t.Errorf("%s: %q on the slot answers for %q, want %q", step, decision, got, want)
		}
	}

	refresh("empty Inbox")

	build, docs := ask("1", "build", 1, "once", "deny"), ask("2", "docs", 2, "deny")
	refresh("two requests", build, docs)
	buildSlot := shows("two requests", "1", "build", true, true)
	docsSlot := shows("two requests", "2", "docs", false, true)
	answers("two requests", buildSlot, "once", "1")
	answers("two requests", docsSlot, "once", "")
	answers("two requests", docsSlot, "deny", "2")

	lint := ask("3", "lint", 3, "once", "deny")
	refresh("build answered, lint asks", docs, lint)
	if slotOf("2") != docsSlot {
		t.Errorf("build answered, lint asks: docs moved to another slot")
	}
	lintSlot := shows("build answered, lint asks", "3", "lint", true, true)
	if lintSlot == buildSlot {
		t.Errorf("build answered, lint asks: lint took the slot build left in the same refresh")
	}
	answers("Allow clicked under the label build left", buildSlot, "once", "")
	answers("build answered, lint asks", lintSlot, "once", "3")

	var answered []string
	trayAnswer = func(_ *App, e popEntry, decision string) { answered = append(answered, decision+" "+e.item.ID) }
	t.Cleanup(func() { trayAnswer = nil })
	clicked := func(step string, click func(), want ...string) {
		t.Helper()
		answered = nil
		click()
		if strings.Join(answered, ",") != strings.Join(want, ",") {
			t.Errorf("%s: the click answered %q, want %q", step, answered, want)
		}
	}
	clicked("Allow on lint", a.trayClick(lintSlot, "once"), "once 3")
	clicked("Allow on docs, which accepts no once", a.trayClick(docsSlot, "once"))
	clicked("Deny on docs", a.trayClick(docsSlot, "deny"), "deny 2")
	onLint := a.trayClick(lintSlot, "once")
	for n := 0; lintSlot.key == "i3" || lintSlot.key == ""; n++ {
		if n == 4*trayInboxSlots {
			t.Fatalf("lint's slot was never given to another item")
		}
		id := string(rune('A' + n%26))
		refresh("requests come and go", docs, ask(id+"x", "other", int64(100+n), "once", "deny"))
	}
	clicked("Allow clicked on lint, run after lint left and its slot went to "+lintSlot.key, onLint)
	refresh("lint asks again", docs, lint)
	lintSlot = shows("lint asks again", "3", "lint", true, true)

	lint.Risk = []string{"rm -rf"}
	refresh("lint's command is risky", docs, lint)
	shows("lint's command is risky", "3", "lint", false, true)
	answers("lint's command is risky", lintSlot, "once", "")
	answers("lint's command is risky", lintSlot, "deny", "3")

	var many []daemonclient.AttentionItem
	for i := range trayInboxShown + 3 {
		name := string(rune('a' + i))
		many = append(many, ask(name, name, int64(10+i), "once", "deny"))
	}
	refresh("more requests than the menu lists", many...)

	refresh("all answered")
}
