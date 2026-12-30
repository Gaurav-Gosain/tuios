package phone_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func (r *barRig) openMenu() {
	r.t.Helper()
	name := "Pane menu"
	if r.d.name == aTablet.name {
		name = "Menu of auth-refresh"
	}
	r.tap(name)
}

func (r *barRig) choose(path ...string) {
	r.t.Helper()
	r.openMenu()
	for _, name := range path {
		r.tap(name)
	}
	r.pass(time.Second)
}

// TestFindInPane: the bar finds text without regard to case, goes from match
// to match in both directions, sends nothing to the pane, and gives the
// typing back to the pane when it closes.
func TestFindInPane(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.Screen = "one Apple\r\ntwo apple\r\nno pear\r\n$ " })
	r.choose("Find")
	r.sees("Close the search")
	r.Type("APPLE")
	r.pass(time.Second)
	r.sees("2 matches")
	term := r.b.Pane("w1").Term()
	r.press("Previous match")
	r.sees("2 of 2")
	if got := term.SelectedText(); got != "apple" {
		t.Fatalf("the match is %q", got)
	}
	if r.HasExactText("Copy") || !r.HasExactText("Copy match") {
		t.Fatalf("expected only the match button: %q", r.Texts())
	}
	r.press("Previous match")
	r.sees("1 of 2")
	if got := term.SelectedText(); got != "Apple" {
		t.Fatalf("the older match is %q", got)
	}
	r.press("Next match")
	r.sees("2 of 2")
	r.Type("s")
	r.pass(time.Second)
	r.sees("No match")
	if term.HasSelection() {
		t.Error("the old match is still marked")
	}
	if got := r.got(); got != "" {
		t.Fatalf("the pane got %q", got)
	}
	r.press("Close the search")
	r.hides("Close the search")
	r.Type("ls")
	r.pass(time.Second)
	if got := r.got(); got != "ls" {
		t.Fatalf("after the search the pane got %q", got)
	}
}

// TestBackClosesTheSearch: Back closes the search and not the pane.
func TestBackClosesTheSearch(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	r.choose("Find")
	if !r.back() {
		t.Fatal("Back did nothing")
	}
	r.hides("Close the search")
	r.sees("Pane menu")
}

// TestUnsentTextKeepsTheKeyboard: Discard and Send now take one tap, and the
// keyboard stays open.
func TestUnsentTextKeepsTheKeyboard(t *testing.T) {
	side := device{"side", 874, 402, 24, 0, 16, 0}
	for _, d := range []device{aPhone, side, aTablet} {
		for _, label := range []string{"Discard", "Send now"} {
			r := openPane(t, d, "w1", func(b *phonetest.Backend) { b.PaneLate = 4 })
			r.press("Keyboard")
			r.SetInsets(d.top, d.right, 210, d.left)
			r.pass(time.Second)
			r.sees("Your typing waits for you. Check the pane before you send.")
			if !r.HasText(label) {
				r.press("Your typing waits for you. Check the pane before you send.")
				r.pass(time.Second)
			}
			r.press(label)
			r.pass(time.Second)
			if on, _ := r.TextInputActive(); !on || r.b.PaneLate != 0 {
				t.Errorf("%s: after %s, %d bytes wait and the keyboard is open: %v", d.name, label, r.b.PaneLate, on)
			}
			if d.name != aTablet.name && r.HasText(label) {
				t.Errorf("%s: %s stays: %q", d.name, label, r.Texts())
			}
		}
	}
}

// TestSendNowWaitsForTheLink: text cannot go out while the link is lost, and
// the person can still discard it.
func TestSendNowWaitsForTheLink(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.PaneLate, b.PaneErr = 4, phone.Offline })
	r.press("Send now")
	if r.b.PaneLate != 4 {
		t.Error("Send now sent the text without a link")
	}
	r.press("Discard")
	if r.b.PaneLate != 0 {
		t.Error("Discard kept the text")
	}
}

// TestLostLinkSays: the pane says that the link is lost, and that typed keys
// wait.
func TestLostLinkSays(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.PaneErr = phone.Offline })
	r.sees(phone.Offline + " Retrying.")
	r = openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.PaneErr, b.PaneWaiting = phone.Offline, 3 })
	r.sees(phone.Offline)
	r.sees("Your typing waits for the connection.")
}

const lookWords = "View only. devbox does not let this device type in terminals or change them."

// TestViewOnlyStaysWhenTheLinkIsLost: a pane that takes no typing keeps its
// line and gets no key bar while the machine cannot be reached.
func TestViewOnlyStaysWhenTheLinkIsLost(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list") })
	r.a.Set(func(s *phone.Settings) { s.KeyBar = phone.KeyBarAlways })
	r.pass(time.Second)
	r.sees(lookWords)
	r.hides("Actions")
	r.b.Machines[0] = phonetest.Down(r.b.Machines[0])
	r.a.Redraw()
	r.pass(time.Second)
	r.sees(lookWords)
	r.hides("Actions")
	r.Type("ls")
	r.Key(0, ui.KeyEnter)
	r.pass(time.Second)
	if got := r.got(); got != "" {
		t.Errorf("a pane to look at got %q", got)
	}
}

// TestViewOnlySelectionOffersNoPaste: chosen text in a pane that takes no
// typing can be copied, and nothing offers Paste.
func TestViewOnlySelectionOffersNoPaste(t *testing.T) {
	for name, rights := range map[string][]string{"list": {"list"}, "write": {"list", "write"}} {
		t.Run(name, func(t *testing.T) {
			r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.Machines[0].Rights = allows(rights...) })
			b := r.box("Terminal auth-refresh")
			at := ui.Point{X: b.X + 30, Y: b.Y + 18}
			r.finger(ui.TouchBegan, at)
			r.pass(700 * time.Millisecond)
			r.finger(ui.TouchEnded, at)
			r.pass(time.Second)
			r.sees("Copy")
			if got, want := slices.Contains(r.Texts(), "Paste"), name == "write"; got != want {
				t.Errorf("Paste shows: %v, want %v", got, want)
			}
		})
	}
}

// TestMenuOfAnAgentsPane: the menu of an agent's pane opens its conversation,
// and one without an agent has no rows for agents.
func TestMenuOfAnAgentsPane(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	r.openMenu()
	for _, want := range []string{"Paste", "Find", "Conversation", "Changes", "View", "Split right", "Close the pane"} {
		if !r.HasText(want) {
			t.Errorf("no %q in %q", want, r.Texts())
		}
	}
	r = openPane(t, aPhone, "w2")
	r.openMenu()
	if r.HasText("Conversation") {
		t.Errorf("a pane without an agent has %q", r.Texts())
	}
	r.tap("Messages")
	r.until("the terminal reads Messages", func() bool { return r.did("thread") })
}
