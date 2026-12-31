package phone_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func (r *rig) settings(rows ...string) {
	r.t.Helper()
	r.a.SetTab(phone.TabMore)
	r.settle()
	for _, name := range append([]string{"Settings"}, rows...) {
		r.tap(name)
	}
	r.Advance(time.Second)
	r.settle()
}

func keeps(saved *phone.Settings) phone.Hooks {
	return phone.Hooks{SaveSettings: func(s phone.Settings) { *saved = s }}
}

// TestSegmentsFillTheTrack: each choice takes a tap over the full height of its
// track, and the choices of a track are equally wide.
func TestSegmentsFillTheTrack(t *testing.T) {
	for _, d := range devices {
		r := open(t, d)
		r.settings()
		for _, group := range [][]string{{"System", "Dark", "Light"}, {"When needed", "Always"}} {
			var first ui.Rect
			for i, name := range group {
				at, ok := r.AccessByRole(ui.RoleRadio, name)
				if !ok {
					t.Fatalf("%s: no choice %q", d.name, name)
				}
				b := at.UnclippedBounds
				if i == 0 {
					first = b
				}
				if b.H < 44 || !level(b.W, first.W) || !level(b.X, first.X+float32(i)*first.W) {
					t.Errorf("%s: %s is %v, and %s is %v", d.name, name, b, group[0], first)
				}
			}
		}
	}
}

func level(a, b float32) bool { return a-b < 1 && b-a < 1 }

// TestSettingsAreKept: each choice is saved at once with the others as they
// were, and shows as the person left it.
func TestSettingsAreKept(t *testing.T) {
	var saved phone.Settings
	start := phone.Settings{Notifications: true, FitPanes: true, KeyOrder: []string{"esc"}}
	r := openSet(t, aPhone, keeps(&saved), start)
	r.settings()
	r.tap("Dark")
	r.tap("Always")
	r.flip("Fit terminals to this device")
	if saved.Appearance != phone.AppearanceDark || saved.KeyBar != phone.KeyBarAlways || saved.FitPanes || !saved.Notifications || len(saved.KeyOrder) != 1 {
		t.Fatalf("saved %+v", saved)
	}
	r.flip("Fit terminals to this device")
	if !saved.FitPanes {
		t.Fatalf("saved %+v", saved)
	}
	r = openSet(t, aPhone, phone.Hooks{}, saved)
	r.settings()
	for name, on := range map[string]bool{"Dark": true, "System": false, "Always": true, "When needed": false} {
		if at, ok := r.AccessByRole(ui.RoleRadio, name); !ok || at.Checked != on {
			t.Errorf("%s is %+v, want %v", name, at.Checked, on)
		}
	}
}

func (r *rig) flip(label string) {
	r.t.Helper()
	at := r.toggle(label)
	r.ClickAt(ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2})
	r.Advance(time.Second)
	r.settle()
}

func (r *rig) toggle(label string) ui.AccessInfo {
	r.t.Helper()
	for _, i := range r.AccessAll() {
		if i.Role == ui.RoleSwitch && len(i.Name) >= len(label) && i.Name[:len(label)] == label {
			return i
		}
	}
	r.t.Fatalf("no switch %q", label)
	return ui.AccessInfo{}
}

// TestShortcutSettings: a shortcut that is off is saved by its keys, and the
// page has each shortcut of the app.
func TestShortcutSettings(t *testing.T) {
	var saved phone.Settings
	was := map[string]bool{"ctrl+0": true}
	r := openSet(t, aTablet, keeps(&saved), phone.Settings{DisabledShortcuts: was})
	r.settings()
	r.sees("1 off")
	r.tap("Keyboard shortcuts")
	n := 0
	for _, i := range r.AccessAll() {
		if i.Role == ui.RoleSwitch {
			n++
		}
	}
	want := 0
	for _, keys := range appui.DefaultChords {
		want += len(keys)
	}
	if n != want {
		t.Errorf("the page has %d shortcuts, want %d", n, want)
	}
	r.sees("Ctrl + Tab")
	r.flip("Next terminal")
	if !maps.Equal(saved.DisabledShortcuts, map[string]bool{"ctrl+0": true, "ctrl+tab": true}) {
		t.Fatalf("saved %v", saved.DisabledShortcuts)
	}
	if len(was) != 1 {
		t.Errorf("the settings before changed: %v", was)
	}
	r.flip("Normal text size")
	if !maps.Equal(saved.DisabledShortcuts, map[string]bool{"ctrl+tab": true}) {
		t.Fatalf("saved %v", saved.DisabledShortcuts)
	}
}

// TestNotificationsAskOnce: the system asks the person when notifications go on
// for the first time, and never again.
func TestNotificationsAskOnce(t *testing.T) {
	asked := 0
	h := phone.Hooks{AskNotify: func() { asked++ }, PushStatus: func() string { return "Notifications come through ntfy from devbox." }}
	r := openSet(t, aPhone, h, phone.Settings{})
	r.settings("Notifications")
	r.hides("Notifications come through ntfy from devbox.")
	r.flip("An agent needs your answer")
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	r.flip("Also while the app is closed")
	r.sees("Notifications come through ntfy from devbox.")
	r.flip("An agent needs your answer")
	r.hides("Notifications come through ntfy from devbox.")
	r.flip("An agent needs your answer")
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
}

// TestNotificationsWaitForAUse: the system asks nothing at the start and after a
// machine is there. The first agent at work or in need brings a line, Turn on
// opens the question of the system, and Not now is the last word.
func TestNotificationsWaitForAUse(t *testing.T) {
	const line = "Get a message when an agent needs you?"
	for _, d := range devices {
		for _, choice := range []string{"Turn on", "Not now"} {
			asked, blocked, saved := 0, true, phone.Settings{}
			h := phone.Hooks{AskNotify: func() { asked++ }, NotifyBlocked: func() bool { return blocked }, LiveCard: true, SaveSettings: func(s phone.Settings) { saved = s }}
			all := phonetest.New().Machines
			r := openWith(t, d, h, func(b *phonetest.Backend) { b.Machines = nil })
			show := func(ms []phone.Machine) {
				r.b.Change(func() { r.b.Machines = ms })
				r.a.Redraw()
				r.settle()
			}
			idle := slices.Clone(all)
			for i := range idle {
				idle[i].State.Agents, idle[i].State.Items = nil, nil
			}
			r.hides(line)
			show(idle)
			r.hides(line)
			show(all)
			r.sees(line)
			if asked != 0 {
				t.Fatalf("%s: the system asked before the person did", d.name)
			}
			r.tap(choice)
			r.hides(line)
			on := choice == "Turn on"
			if on != (asked == 1) || saved.NotifyAsked != on || saved.NotifyLater == on || saved.Notifications != on || saved.NoLiveCard == on {
				t.Fatalf("%s: %s asked %d times and saved %+v", d.name, choice, asked, saved)
			}
			if on {
				blocked = false
				continue
			}
			r = openSet(t, d, h, saved)
			r.hides(line)
			r.settings("Notifications")
			r.flip("An agent needs your answer")
			if asked != 1 || !saved.Notifications || !saved.NotifyAsked {
				t.Fatalf("%s: the setting asked %d times and saved %+v", d.name, asked, saved)
			}
		}
	}
}

// TestALoweredCardHasAWayOut: when Android does not keep the card at the top,
// its page says so and opens the settings, and not while the card is off.
func TestALoweredCardHasAWayOut(t *testing.T) {
	opened := 0
	h := phone.Hooks{LiveCard: true, CardInWords: true, CardLowered: func() bool { return true }, RaiseCard: func() { opened++ }}
	r := openSet(t, aPhone, h, phone.Settings{NotifyAsked: true})
	r.settings("Live card")
	r.tap("Open the device settings")
	if opened != 1 {
		t.Fatalf("opened %d times", opened)
	}
	r.flip("Agents at work")
	r.hides("Open the device settings")
}

// TestBlockedNotificationsHaveAWayOut: when the device blocks them, the page
// says so and opens the settings of the device.
func TestBlockedNotificationsHaveAWayOut(t *testing.T) {
	opened := 0
	h := phone.Hooks{NotifyBlocked: func() bool { return true }, NotifySettings: func() { opened++ }, PushStatus: func() string { return "They come from devbox." }}
	r := openSet(t, aPhone, h, phone.Settings{Notifications: true, NotifyAsked: true, PushClosed: true})
	r.settings("Notifications")
	r.tap("Open the device settings")
	if opened != 1 {
		t.Fatalf("opened %d times", opened)
	}
	r.hides("They come from devbox.")
	r.flip("An agent needs your answer")
	r.hides("Open the device settings")
}

// TestTheKeyOfTheDeviceIsCopied: the page shows the whole key and copies it.
func TestTheKeyOfTheDeviceIsCopied(t *testing.T) {
	copied := ""
	r := openSet(t, aTablet, phone.Hooks{Copy: func(s string) { copied = s }, Version: "1.2.3"}, phone.Settings{})
	r.settings()
	r.sees(r.b.PublicKey())
	r.sees("1.2.3")
	r.tap("Copy")
	if copied == "" || copied != r.b.PublicKey() {
		t.Fatalf("copied %q", copied)
	}
}

// TestLockScreenSettings: a locked screen shows who asks until the person picks
// more or less. A touch there allows a request only when the person says so, and
// only while the screen shows the whole question.
func TestLockScreenSettings(t *testing.T) {
	asked := 0
	var saved phone.Settings
	h := keeps(&saved)
	h.LiveCard, h.AskNotify = true, func() { asked++ }
	r := openSet(t, aPhone, h, phone.Settings{Notifications: true, NoLiveCard: true})
	r.settings("Notifications")
	r.sees("You can reject a request there.")
	r.hides("Answer without an unlock")
	r.tap("Everything")
	r.flip("Answer without an unlock")
	if saved.Lock != (phone.LockRule{Show: phone.LockFull, Allow: true}) {
		t.Fatalf("saved %+v", saved.Lock)
	}
	r.tap("Nothing")
	r.hides("Answer without an unlock")
	r.sees("Questions show after you unlock this device.")
	r.tap("Live card")
	r.hides("One line for each agent.")
	r.flip("Agents at work")
	if saved.NoLiveCard || asked != 1 {
		t.Fatalf("the card is off %v, asked %d times", saved.NoLiveCard, asked)
	}
}

// TestTheLookOfTheLiveCard: each look shows its picture, and a touch on it
// picks it.
func TestTheLookOfTheLiveCard(t *testing.T) {
	for _, d := range []device{aPhone, aTablet} {
		var saved phone.Settings
		h := keeps(&saved)
		h.LiveCard, h.AskNotify = true, func() {}
		r := openSet(t, d, h, phone.Settings{NotifyAsked: true})
		r.settings("Live card")
		r.sees("git push origin billing-split")
		for _, x := range []struct {
			tap  string
			look livecard.Look
		}{
			{"One task, One agent, with its step and its plan.", livecard.Task},
			{"All agents, One line for each agent.", livecard.List},
			{"Tilly, Tilly tells you what the agent says.", livecard.Tilly},
			{"Automatic, The card shows what fits: a question, one task, or all agents.", livecard.Automatic},
		} {
			if x.look == livecard.Automatic {
				r.Scroll(ui.Point{X: d.w / 2, Y: 400}, 0, -5000)
				r.settle()
			}
			r.tap(x.tap)
			if saved.LiveCardLook != x.look {
				t.Fatalf("a touch on %q saved %q", x.tap, saved.LiveCardLook)
			}
		}
	}
}

// TestShortcutsWorkOnEachPage: the keys for Settings, Home and the next question
// work while no terminal is on the screen. A shortcut that is off does nothing,
// and it works again at once when it is on.
func TestShortcutsWorkOnEachPage(t *testing.T) {
	r := openSet(t, aTablet, phone.Hooks{}, phone.Settings{DisabledShortcuts: map[string]bool{"ctrl+,": true}})
	press := func(mods ui.Modifiers, k ui.Key) {
		r.Key(mods, k)
		r.settle()
	}
	press(ui.Ctrl, ui.KeyComma)
	r.hides("Keyboard shortcuts")
	r.settings("Keyboard shortcuts")
	r.flip("Settings")
	press(ui.Ctrl|ui.Shift, ui.KeyA)
	r.sees("2 need you")
	press(ui.Ctrl, ui.KeyComma)
	r.sees("Keyboard shortcuts")
	press(ui.Ctrl, ui.KeyComma)
	if !r.back() {
		t.Fatal("Back does nothing")
	}
	r.sees("2 need you")
}

func TestSettingsShowsEachHomeLayoutBeforeSelection(t *testing.T) {
	var saved phone.Settings
	r := openWith(t, aPhone, keeps(&saved))
	r.settings()
	for _, words := range []string{"Questions are at the top. Your agents are below.", "A text box is always ready for new work.", "Each project shows its own agents."} {
		r.sees(words)
	}
	for _, option := range []struct{ name, id string }{{"By project", "projects"}, {"Start work", "ask"}, {"Needs you", "needs-you"}} {
		r.tap(option.name)
		if saved.HomeView != option.id || !saved.HomeAsked || !saved.Notifications {
			t.Fatalf("After %q, Settings kept %+v", option.name, saved)
		}
		for _, name := range []string{"Needs you", "Start work", "By project"} {
			b := r.starts(name + ", ")
			if b.Selected != (option.name == name) || b.Bounds.H < 44 {
				t.Errorf("After %q, %q selected %v at %v", option.name, name, b.Selected, b.Bounds)
			}
		}
	}
}

// TestSettingsOpen checks that the controls are ready when the page comes
// into view. With reduced motion the first frame is already the full page.
func TestSettingsOpen(t *testing.T) {
	for _, d := range devices {
		for _, still := range []bool{false, true} {
			r := openSet(t, d, phone.Hooks{}, onlyTerminals(), plainPanes)
			r.SetReduceMotion(still)
			r.a.SetTab(phone.TabMore)
			r.settle()
			if err := r.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			r.sees("Appearance")
			if !still {
				r.Frame()
			}
			r.sees("Key order")
			r.sees("Key of this device")
		}
	}
}
