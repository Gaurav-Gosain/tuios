package phone_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type barRig struct {
	*rig
	d     device
	verbs []string
}

func openPane(t *testing.T, d device, window string, prep ...func(*phonetest.Backend)) *barRig {
	t.Helper()
	r := &barRig{d: d}
	r.rig = open(t, d, append(prep, func(b *phonetest.Backend) {
		st := &b.Machines[0].State
		st.Items, st.Inbox = nil, appui.Inbox{}
		b.On = map[string]func(string, map[string]any) (any, error){
			"list-keys": func(string, map[string]any) (any, error) {
				return map[string]any{"leader": "ctrl+a", "prefix_keys": map[string][]string{"split_vertical": {"v"}, "new_window": {"c"}}}, nil
			},
			"split-window": func(_ string, p map[string]any) (any, error) {
				side, _ := p["side"].(string)
				r.verbs = append(r.verbs, "split "+side)
				return map[string]any{}, nil
			},
		}
	})...)
	r.a.Set(func(s *phone.Settings) { s.KeyBar = phone.KeyBarAlways })
	r.a.LoadPage(r.Tester, func() {
		r.a.Open(phone.Route{Kind: phone.RoutePane, Machine: "devbox", Session: "web", Window: window, Title: "reader", Harness: "claude-code"}, false)
		r.pass(time.Second)
	})
	r.settle()
	return r
}

func (r *barRig) pass(d time.Duration) {
	r.Advance(d)
}

func (r *barRig) keyboard(on bool) {
	low := r.d.bottom
	if on {
		low = 300
	}
	r.SetInsets(r.d.top, r.d.right, low, r.d.left)
	r.pass(time.Second)
}

func (r *barRig) box(name string) ui.Rect {
	r.t.Helper()
	i, ok := r.AccessNamed(name)
	if !ok {
		r.t.Fatalf("%q does not show: %q", name, r.Texts())
	}
	return i.Bounds
}

func (r *barRig) at(name string) ui.Point {
	phonetest.Reach(r.Tester, name, r.pass)
	b := r.box(name)
	if strings.HasPrefix(name, "Terminal ") {
		return ui.Point{X: b.X + b.W*0.85, Y: b.Y + b.H/2}
	}
	return ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
}

func (r *barRig) finger(phase ui.TouchPhase, at ui.Point) {
	r.Touch(1, phase, at)
	switch phase {
	case ui.TouchBegan:
		r.FingerDown(at)
	case ui.TouchMoved:
		r.FingerMove(at)
	default:
		r.FingerUp(at)
	}
	r.pass(16 * time.Millisecond)
}

func (r *barRig) press(name string) {
	r.t.Helper()
	at := r.at(name)
	r.finger(ui.TouchBegan, at)
	r.finger(ui.TouchEnded, at)
	r.pass(50 * time.Millisecond)
}

func (r *barRig) got() string { return r.b.Pane("w1").Got() }

// TestTrayKeepsThePromptInSight: the open tray moves the prompt above itself,
// and the pane keeps the size that it had.
func TestTrayKeepsThePromptInSight(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.Screen = strings.Repeat("line\r\n", 60) + "$ " })
	r.a.Set(func(s *phone.Settings) { s.FitPanes = true })
	r.pass(time.Second)
	size := func() [2]int { f := r.b.Pane("w1").Term().Frame(); return [2]int{f.Cols, f.Rows} }
	for _, up := range []bool{true, false} {
		r.keyboard(up)
		end := func() float32 { b := r.box("Terminal auth-refresh"); return b.Y + b.H }
		was, rest := size(), end()
		for _, c := range [][2]string{{"Actions", "Split right"}, {"Prefix", "Split right"}} {
			r.press(c[0])
			r.pass(time.Second)
			if top := r.box(c[1]).Y; end() > top {
				t.Errorf("keyboard %v, %s: the terminal ends at %v, under the tray at %v", up, c[0], end(), top)
			}
			if size() != was {
				t.Errorf("keyboard %v, %s: the pane is %v now, it was %v", up, c[0], size(), was)
			}
		}
		r.press("Actions")
		r.pass(time.Second)
		if end() != rest {
			t.Errorf("with the tray shut the terminal ends at %v, it was %v", end(), rest)
		}
	}
}

// TestNoticeKeepsOffTheKeys: a notice covers neither the keys nor the open tray.
func TestNoticeKeepsOffTheKeys(t *testing.T) {
	for _, d := range devices {
		r := openPane(t, d, "w1")
		for _, name := range []string{"Actions", "Enlarge"} {
			r.a.Toast("The pane closed.")
			r.pass(time.Second)
			note, ok := r.Find("The pane closed.")
			if !ok {
				t.Fatal(r.Texts())
			}
			phonetest.Reach(r.Tester, name, r.pass)
			if key := r.box(name); note.Y+note.H > key.Y {
				t.Errorf("%s: the notice at %v covers %s at %v", d.name, note, name, key)
			}
			if name == "Actions" {
				r.press(name)
			}
		}
	}
}

// TestModifierLock: a tap holds ctrl for one key, a double tap holds it until
// the next tap.
func TestModifierLock(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	r.press("Keyboard")
	r.press("Ctrl")
	r.Type("a")
	r.Type("a")
	r.pass(time.Second)
	r.press("Ctrl")
	r.press("Ctrl")
	if i, _ := r.AccessNamed("Ctrl"); i.Description != "Locked" {
		t.Errorf("a locked key says %q", i.Description)
	}
	r.Type("b")
	r.Type("b")
	r.pass(time.Second)
	r.press("Ctrl")
	r.Type("c")
	if got := r.got(); got != "\x01a\x02\x02c" {
		t.Fatalf("the pane got %q", got)
	}
}

// TestMoreKeys: a long press on a key opens its related keys, and sends only
// the one that the person takes.
func TestMoreKeys(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	for _, c := range [][3]string{{"Ctrl", "Ctrl+D", "\x04"}, {"Tab", "Shift+Tab", "\x1b[Z"}, {"Alt", "Alt+B", "\x1bb"}, {"Ctrl", "Ctrl+C", "\x03"}} {
		before := r.got()
		at := r.at(c[0])
		r.finger(ui.TouchBegan, at)
		r.pass(800 * time.Millisecond)
		r.finger(ui.TouchEnded, at)
		r.pass(300 * time.Millisecond)
		if got := r.got(); got != before {
			t.Fatalf("a held %s sent %q", c[0], strings.TrimPrefix(got, before))
		}
		r.press(c[1])
		r.pass(300 * time.Millisecond)
		if got := strings.TrimPrefix(r.got(), before); got != c[2] {
			t.Errorf("%s sent %q, want %q", c[1], got, c[2])
		}
	}
}

// TestSwipeOverTheKeys: a swipe that starts on a key shows the keys after it
// and sends nothing.
func TestSwipeOverTheKeys(t *testing.T) {
	r := openPane(t, aPhone, "w2")
	first := []string{"Esc", "Tab", "Ctrl", "Left", "Up", "Down", "Right"}
	board := r.box("Keyboard")
	for _, name := range first {
		if b := r.box(name); b.X < 0 || b.X+b.W > board.X {
			t.Errorf("%s is at %v, and the keyboard key at %v", name, b, board)
		}
	}
	at := r.at("Right")
	r.finger(ui.TouchBegan, at)
	for range 20 {
		at.X -= 12
		r.finger(ui.TouchMoved, at)
	}
	r.finger(ui.TouchEnded, at)
	r.pass(time.Second)
	if b := r.box("Alt"); b.X+b.W > board.X {
		t.Errorf("after the swipe Alt is at %v", b)
	}
	if got := r.b.Pane("w2").Got(); got != "" {
		t.Errorf("the swipe sent %q", got)
	}
}

// TestPrefixShowsTheKeysOfTheMachine: the tray shows the prefix and the keys
// that the machine has now, a tap and the typed key run the action, and Send
// types the prefix into the pane.
func TestPrefixShowsTheKeysOfTheMachine(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	prefix := func() {
		t.Helper()
		r.press("Actions")
		r.press("Prefix")
		r.until("the tray does not show the keys", func() bool { return r.HasText("Send Ctrl+A") && r.HasText("v") })
	}
	ran := func(want string) {
		t.Helper()
		r.until("the app did not run "+want, func() bool {
			return slices.Contains(r.verbs, want) || slices.Contains(r.b.Calls(), want)
		})
	}
	prefix()
	r.press("Split right")
	ran("split right")
	r.press("Keyboard")
	prefix()
	r.Type("c")
	ran("new-window devbox")
	if got := r.got(); got != "" {
		t.Fatalf("the pane got the key after the prefix: %q", got)
	}
	prefix()
	r.press("Send Ctrl+A")
	if got := r.got(); got != "\x01" {
		t.Fatalf("Send typed %q", got)
	}
}

// TestHeldArrowRepeats: a tap sends an arrow once. A held one repeats, and
// stops when the finger lifts or the system takes it.
func TestHeldArrowRepeats(t *testing.T) {
	r := openPane(t, aTablet, "w1")
	r.press("Left")
	r.pass(time.Second)
	if got := r.got(); got != "\x1b[D" {
		t.Fatalf("a tap sent %q", got)
	}
	at := r.at("Left")
	for _, lift := range []ui.TouchPhase{ui.TouchEnded, ui.TouchCanceled} {
		before := len(r.got())
		r.finger(ui.TouchBegan, at)
		r.pass(1400 * time.Millisecond)
		if n := strings.Count(r.got()[before:], "\x1b[D"); n < 14 || n > 21 {
			t.Fatalf("a held arrow sent %d arrows", n)
		}
		r.finger(lift, at)
		sent := r.got()
		r.pass(time.Second)
		if r.got() != sent {
			t.Fatalf("after the finger the pane got %q", strings.TrimPrefix(r.got(), sent))
		}
	}
}

// TestKeyBarKeepsTheKeyboard: no part of a touch on the key bar tells the
// system that typing ended, which is what hides the keyboard. Only the
// keyboard key ends it.
func TestKeyBarKeepsTheKeyboard(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := openPane(t, d, "w1")
			if r.HasText("Allow once") {
				r.tap("Later: auth-refresh")
			}
			typing := func(when, key string, want bool) {
				t.Helper()
				if on, _ := r.TextInputActive(); on != want {
					t.Fatalf("%s, %s: the pane takes text %v", key, when, on)
				}
			}
			r.press("Terminal auth-refresh")
			typing("a tap on the pane", "", true)
			r.keyboard(true)
			keys := []string{"Esc", "Tab", "Ctrl", "Ctrl", "Alt", "Alt", "Actions", "Paste", "Actions", "Prefix", "Back to the actions", "Prefix", "Enlarge", "Actions", "Actions"}
			for _, key := range append(keys, "Left", "Right", "Up", "Down") {
				at := r.at(key)
				r.finger(ui.TouchBegan, at)
				typing("the finger is down", key, true)
				r.pass(100 * time.Millisecond)
				typing("the finger holds", key, true)
				r.finger(ui.TouchEnded, at)
				r.pass(300 * time.Millisecond)
				typing("the finger lifted", key, true)
			}
			r.press("Keyboard")
			typing("the key closes it", "Keyboard", false)
			r.keyboard(false)
			r.press("Esc")
			typing("another key", "Esc", false)
			r.press("Keyboard")
			typing("the key opens it again", "Keyboard", true)
		})
	}
}

// TestTabletKeysComeWithTheKeyboard: a tablet shows the keys while its keyboard
// is on the screen, and all the time only when the person asks for that.
func TestTabletKeysComeWithTheKeyboard(t *testing.T) {
	r := openPane(t, aTablet, "w1")
	r.a.Set(func(s *phone.Settings) { s.KeyBar = phone.KeyBarAuto })
	r.pass(time.Second)
	r.hides("Esc")
	r.keyboard(true)
	r.sees("Esc")
	r.keyboard(false)
	r.hides("Esc")
	r.choose("View", "Key bar")
	r.pass(time.Second)
	r.sees("Esc")
	r.keyboard(true)
	r.keyboard(false)
	r.sees("Esc")
	r.a.Set(func(s *phone.Settings) { s.KeyBar = phone.KeyBarAlways })
	r.choose("View", "Key bar")
	r.pass(time.Second)
	r.hides("Esc")
}

// TestKeyBarOrder: the bar draws the keys in the saved order. A key that the
// saved order does not name goes last, and an unknown name does nothing.
func TestKeyBarOrder(t *testing.T) {
	r := openPane(t, aTablet, "w1")
	r.a.Set(func(s *phone.Settings) { s.KeyOrder = []string{"send:ctrl+c", "gone", "send:tab"} })
	r.pass(time.Second)
	last := float32(0)
	for _, k := range []string{"^C", "Tab", "Esc", "Ctrl", "Alt"} {
		at := r.box(k)
		if at.X <= last {
			t.Fatalf("%s is at %v after %v", k, at.X, last)
		}
		last = at.X
	}
}

const touchKey = 28

// TestTheKeysOfAnAgent: the first keys are those of a shell, so that no key
// moves. Stop is there only while the agent works, and it sends Escape.
func TestTheKeysOfAnAgent(t *testing.T) {
	first := []string{"Esc", "Ctrl", "Up", "Next key page"}
	for _, c := range []struct {
		name, window string
		works        bool
		mode         bool
	}{
		{"a shell", "w2", false, false},
		{"an agent that waits", "w1", false, true},
		{"an agent that works", "w1", true, true},
		{"an agent that works, on a small phone", "w1", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := aPhone
			if strings.HasSuffix(c.name, "small phone") {
				d = device{name: "small", w: 320, h: 568, top: 20}
			}
			r := openPane(t, d, c.window, func(b *phonetest.Backend) {
				for i := range b.Machines[0].State.Agents {
					b.Machines[0].State.Agents[i].State = dc.AgentIdle
					if c.works {
						b.Machines[0].State.Agents[i].State = dc.AgentWorking
					}
				}
			})
			last := float32(-1)
			keys := slices.Clone(first)
			if c.mode {
				keys = append(keys, "Mode")
			}
			for _, k := range append(keys, "Actions") {
				at := r.box(k)
				if at.X <= last {
					t.Errorf("%s is at %v after %v", k, at.X, last)
				}
				last = at.X
			}
			for _, pair := range [][2]string{{"Esc", "Tab"}, {"Ctrl", "Left"}, {"Up", "Down"}, {"Next key page", "Right"}, {"Actions", "Keyboard"}} {
				sameColumn(t, r, pair[0], pair[1])
			}
			if c.works {
				sameColumn(t, r, "Stop", "Mode")
			}
			for k, want := range map[string]bool{"Mode": c.mode, "Stop": c.works} {
				if _, ok := r.AccessNamed(k); ok != want {
					t.Errorf("the bar has %s: %v", k, ok)
				}
			}
			esc := r.box("Esc")
			r.press("Next key page")
			r.pass(time.Second)
			if alt := r.box("Alt"); alt.X != esc.X || alt.Y != esc.Y || abs(alt.W-esc.W) > 0.01 {
				t.Errorf("Alt at %v should replace Esc at %v", alt, esc)
			}
			r.press("Previous key page")
			r.pass(time.Second)
			if c.works {
				if at, _ := r.AccessNamed("Stop"); at.UnclippedBounds.X < 0 || at.UnclippedBounds.X+at.UnclippedBounds.W > r.d.w-2*touchKey {
					t.Errorf("Stop is not on the first page: %v", at.UnclippedBounds)
				}
				r.press("Stop")
				r.until("Stop sends Escape", func() bool { return r.did("send-keys") })
				if got := r.got(); got != "" {
					t.Errorf("Stop typed %q past the check for a question", got)
				}
			}
		})
	}
}

func sameColumn(t *testing.T, r *barRig, upper, lower string) {
	t.Helper()
	a, b := r.box(upper), r.box(lower)
	if a.X != b.X || a.W != b.W || a.Y+a.H != b.Y {
		t.Errorf("%s at %v and %s at %v are out of line", upper, a, lower, b)
	}
}

func TestKeyBarTouchTargets(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone, aTablet} {
		for _, work := range []bool{true, false} {
			r := openPane(t, d, "w1", func(b *phonetest.Backend) {
				if work {
					b.Machines[0].State.Agents[0].State = dc.AgentWorking
				}
			})
			for _, up := range []bool{false, true} {
				r.keyboard(up)
				for _, key := range []string{"Esc", "Tab", "Ctrl", "Actions", "Keyboard", "Stop"} {
					if !work && key == "Stop" {
						continue
					}
					box := r.box(key)
					if box.W < 43.99 || box.H < 43.99 || box.X < 0 || box.X+box.W > d.w+0.01 {
						t.Errorf("%s working %v typing %v, %s at %v", d.name, work, up, key, box)
					}
				}
			}
		}
	}
}

func TestSwipeToEveryKeyWithMode(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone} {
		for _, working := range []bool{false, true} {
			r := openPane(t, d, "w1", func(b *phonetest.Backend) {
				if working {
					b.Machines[0].State.Agents[0].State = dc.AgentWorking
				}
			})
			r.SetPreferences(ui.Preferences{TextScale: 2})
			r.SetInsets(d.top, d.right, 253, d.left)
			r.pass(time.Second)
			mode, actions, board := r.box("Mode"), r.box("Actions"), r.box("Keyboard")
			check := func(keys ...string) {
				t.Helper()
				for _, k := range keys {
					b := r.box(k)
					if b.W < 43.99 || b.H < 43.99 || b.X < appui.PhoneMargin-0.01 || b.X+b.W > mode.X+0.01 || b.Y < actions.Y-0.01 || b.Y+b.H > board.Y+board.H+0.01 {
						t.Errorf("%s working %v, %s at %v", d.name, working, k, b)
					}
				}
				if mode != r.box("Mode") || actions != r.box("Actions") || board != r.box("Keyboard") {
					t.Errorf("%s working %v, a fixed key moved", d.name, working)
				}
			}
			swipe := func(back bool) {
				left := float32(appui.PhoneMargin)
				width := mode.X - left - 4
				at := ui.Point{X: left + width*0.875, Y: actions.Y + 22}
				step := -width / 20
				if back {
					at.X, step = left+width*0.125, -step
				}
				r.finger(ui.TouchBegan, at)
				for range 15 {
					at.X += step
					r.finger(ui.TouchMoved, at)
				}
				r.finger(ui.TouchEnded, at)
				r.pass(time.Second)
			}
			check("Esc", "Tab", "Ctrl", "Left", "Up", "Down", "Right")
			swipe(false)
			check("Alt", "^C", "Home", "End", "PgUp", "PgDn", "Inbox")
			swipe(true)
			check("Esc", "Right")
			if got := r.got(); got != "" {
				t.Errorf("A swipe sent %q", got)
			}
		}
	}
}

func TestSwitchFromTheShortTray(t *testing.T) {
	r := openPane(t, aSmallPhone, "w1")
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.pass(time.Second)
	r.press("Keyboard")
	r.SetInsets(aSmallPhone.top, 0, 253, 0)
	r.pass(time.Second)
	r.Type("a")
	r.press("Ctrl")
	r.press("Actions")
	r.pass(time.Second)
	r.press("Next pane")
	r.pass(time.Second)
	if !r.typing() {
		t.Fatal("The keyboard closed while switching panes.")
	}
	r.Type("b")
	r.pass(time.Second)
	r.want("a", "b")
}

func TestTypingKeysStayInPlaceWhenWorkStarts(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone} {
		r := openPane(t, d, "w1", func(b *phonetest.Backend) {
			b.Machines[0].State.Agents[0].State = dc.AgentIdle
		})
		r.press("Keyboard")
		r.keyboard(true)
		r.pass(time.Second)
		keys := map[string]ui.Rect{}
		for _, name := range []string{"Esc", "Tab", "Ctrl", "Left", "Actions", "Keyboard"} {
			keys[name] = r.box(name)
		}
		r.b.Change(func() { r.b.Machines[0].State.Agents[0].State = dc.AgentWorking })
		r.a.Redraw()
		r.pass(time.Second)
		r.pass(time.Second)
		r.box("Stop")
		for name, was := range keys {
			if now := r.box(name); int(now.Center().X*2+0.5) != int(was.Center().X*2+0.5) || now.Y != was.Y {
				t.Errorf("On %s, %s moved from %v to %v.", d.name, name, was, now)
			}
		}
	}
}

func TestPaneMenuKeepsItsHeightWithReducedMotion(t *testing.T) {
	a := phone.New(phonetest.New(), phone.Hooks{}, phone.Settings{FitPanes: true})
	a.SetTab(phone.TabTerminal)
	tt := ui.NewTesterWith(a.View, 402, 874, ui.TesterOptions{ReduceMotion: true})
	defer tt.Close()
	tt.SetInsets(62, 0, 34, 0)
	tt.Advance(time.Second)
	pane, ok := tt.AccessNamed("Pane menu")
	if !ok {
		t.Fatal("The pane menu is missing.")
	}
	tt.FingerDown(pane.Bounds.Center())
	tt.FingerUp(pane.Bounds.Center())
	tt.Advance(0)
	first, ok := tt.AccessNamed("Split right")
	tt.Advance(time.Second)
	last, ready := tt.AccessNamed("Split right")
	if !ok || !ready || first.UnclippedBounds.Y != last.UnclippedBounds.Y {
		t.Errorf("Split right moves from %v to %v.", first.UnclippedBounds, last.UnclippedBounds)
	}
}

func TestLargeTrayLeavesRoomForThePrompt(t *testing.T) {
	r := openPane(t, aPhone, "w1", func(b *phonetest.Backend) { b.Screen = strings.Repeat("line\r\n", 60) + "$ " })
	r.a.Set(func(s *phone.Settings) { s.FitPanes = true })
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.pass(time.Second)
	r.press("Actions")
	r.pass(time.Second)
	pane := r.box(leftPane)
	first, down := r.box("Split right"), r.box("Split down")
	if first.Y < pane.Y+pane.H || down.Y < first.Y+first.H || down.Y+down.H > r.box("Keyboard").Y {
		t.Errorf("Terminal at %v, split actions at %v and %v", pane, first, down)
	}
}

func TestTrayWithAQuestionOnAShortPhone(t *testing.T) {
	d := aSmallPhone
	r := open(t, d)
	r.a.SetTab(phone.TabTerminal)
	r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.SetInsets(d.top, d.right, 253, d.left)
	r.settle()
	r.tap("Actions")
	r.settle()
	item, ok := r.AccessNamed("More actions")
	b := item.Bounds
	if !ok || b.H < 44 || b.H > 64 || b.Y+b.H > d.h-253-44 {
		t.Fatalf("The short tray shows More at %v", b)
	}
}

func TestModeStaysOnEveryKeyPage(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone} {
		for _, works := range []bool{false, true} {
			r := openPane(t, d, "w1", func(b *phonetest.Backend) {
				if works {
					b.Machines[0].State.Agents[0].State = dc.AgentWorking
				}
			})
			for _, typing := range []bool{false, true} {
				r.keyboard(typing)
				mode := r.box("Mode")
				board := r.box("Keyboard")
				if mode.X < appui.PhoneMargin || mode.X+mode.W > board.X+0.01 || mode.W < 43.99 || mode.H < 43.99 || board.X+board.W > d.w-appui.PhoneMargin+0.01 {
					t.Errorf("%s working %v typing %v, Mode at %v and Keyboard at %v", d.name, works, typing, mode, board)
				}
				for _, key := range []string{"Alt", "Esc"} {
					r.at(key)
					r.pass(time.Second)
					if b := r.box("Mode"); b != mode {
						t.Errorf("Mode moved from %v to %v on the page with %s", mode, b, key)
					}
				}
				if x := r.box("Esc").X; x < appui.PhoneMargin-0.01 {
					t.Errorf("Esc at %g", x)
				}
			}
		}
	}
}

func TestTrayGridAndPageKey(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone} {
		t.Run(d.name, func(t *testing.T) {
			r := openPane(t, d, "w1", func(b *phonetest.Backend) { b.Machines[0].State.Agents[0].State = dc.AgentWorking })
			esc, stop, mode := r.box("Esc"), r.box("Stop"), r.box("Mode")
			check := func(names ...string) {
				t.Helper()
				for _, name := range names {
					key := r.box(name)
					if key.W < 43.99 || key.W < esc.W-0.01 || key.W > esc.W+0.01 || key.H != 44 || key.X < appui.PhoneMargin-0.01 || key.X+key.W > d.w-appui.PhoneMargin+0.01 {
						t.Errorf("%s at %v. Esc at %v.", name, key, esc)
					}
				}
				if stop != r.box("Stop") || mode != r.box("Mode") {
					t.Error("Stop or Mode moved with the key page.")
				}
			}
			check("Esc", "Tab", "Ctrl", "Left", "Up", "Down", "Right", "Next key page", "Keyboard", "Actions", "Mode", "Stop")
			at := r.box("Next key page").Center()
			r.press("Next key page")
			r.pass(time.Second)
			prev := r.box("Previous key page")
			if at.X < prev.X || at.X > prev.X+prev.W || at.Y < prev.Y || at.Y > prev.Y+prev.H {
				t.Errorf("The page key moved from %v to %v", at, prev)
			}
			check("Alt", "^C", "Home", "End", "PgUp", "PgDn", "Inbox", "Previous key page")
			sameColumn(t, r, "Alt", "End")
			sameColumn(t, r, "^C", "PgUp")
			sameColumn(t, r, "Home", "PgDn")
			sameColumn(t, r, "Previous key page", "Inbox")
			if r.box("Alt").X != esc.X {
				t.Error("the second page shifted")
			}
			r.press("Previous key page")
			r.pass(time.Second)
			check("Esc", "Ctrl", "Left")
			r.press("Actions")
			r.pass(time.Second)
			if h := d.h - d.bottom - r.box("Split right").Y + 4; h > 196.01 {
				t.Errorf("The open tray takes %g points. The limit is 196.", h)
			}
			if got := r.got(); got != "" {
				t.Errorf("Changing pages sent %q.", got)
			}
		})
	}
}

func TestTrayArrowsFollowTheKeyboard(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone} {
		for _, window := range []string{"w1", "w2"} {
			r := openPane(t, d, window, func(b *phonetest.Backend) { b.Machines[0].State.Agents[0].State = dc.AgentWorking })
			for _, typing := range []bool{false, true} {
				r.keyboard(typing)
				left, up, down, right := r.box("Left"), r.box("Up"), r.box("Down"), r.box("Right")
				if left.Y != down.Y || right.Y != down.Y || left.X >= down.X || down.X >= right.X || up.Y+up.H != down.Y || up.X != down.X || up.W != down.W {
					t.Errorf("%s %s typing %t, Left %v Up %v Down %v Right %v", d.name, window, typing, left, up, down, right)
				}
				for _, box := range []ui.Rect{left, up, down, right} {
					if box.W < 43.99 || box.H < 44 {
						t.Errorf("Small arrow at %v", box)
					}
				}
			}
			r.press("Left")
			r.press("Up")
			r.press("Down")
			r.press("Right")
			if got := r.b.Pane(window).Got(); got != "\x1b[D\x1b[A\x1b[B\x1b[C" {
				t.Errorf("Arrows sent %q", got)
			}
		}
	}
}

func TestKeyboardStaysOpenForControlKeys(t *testing.T) {
	for _, d := range []device{{"phone", 393, 852, 59, 0, 34, 0}, {"tablet", 1024, 768, 24, 0, 20, 0}} {
		t.Run(d.name, func(t *testing.T) {
			set := onlyTerminals()
			set.KeyBar = phone.KeyBarAlways
			base := openSet(t, d, phone.Hooks{}, set, plainPanes, func(b *phonetest.Backend) {
				b.Keyboard = true
				b.Screen = strings.Repeat("Building target\r\n", 60) + "$ "
				b.Panes = append([]dc.WindowRow{{ID: "w3", DisplayName: "monitor"}}, b.Panes[1], b.Panes[0])
			})
			r := &barRig{rig: base, d: d}
			r.SetScale(2)
			r.a.SetTab(phone.TabTerminal)
			r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w3", Title: "monitor"}, false)
			r.until("terminal", func() bool { return r.onScreen("Terminal monitor") })
			r.settle()
			if r.onScreen("Terminal build") {
				r.press("Terminal build")
			} else {
				r.tap("build")
			}
			r.settle()
			if r.onScreen("Enlarge build") {
				r.tap("Enlarge build")
				r.settle()
			}
			r.press("Terminal build")
			if on, _ := r.TextInputActive(); !on {
				r.press("Keyboard")
			}
			r.SetInsets(d.top, 0, 312, 0)
			r.pass(time.Second)
			r.a.Toast("Copied.")
			r.pass(300 * time.Millisecond)
			at := r.at("Ctrl")
			r.finger(ui.TouchBegan, at)
			for i := range 60 {
				if i == 42 {
					r.finger(ui.TouchEnded, at)
				}
				r.pass(16 * time.Millisecond)
				if on, _ := r.TextInputActive(); !on {
					t.Fatalf("Ctrl dismissed the keyboard at frame %d", i)
				}
			}
			top := r.box("Back to the actions")
			if note, ok := r.Find("Copied."); !ok || note.Y+note.H > top.Y {
				t.Errorf("notice %v overlaps the tray at %v", note, top)
			}
			r.press("Ctrl+D")
			if key, ok := r.AccessNamed("Ctrl+D"); ok && !key.Offscreen {
				if note, ok := r.Find("Copied."); ok && note.Y+note.H > key.Bounds.Y {
					t.Errorf("notice %v overlaps Ctrl+D at %v as the tray closes", note, key.Bounds)
				}
			}
			if on, _ := r.TextInputActive(); !on || r.got() != "\x04" {
				t.Fatalf("after Ctrl+D: typing %t, sent %q", on, r.got())
			}
		})
	}
}

func TestShellSplitKeys(t *testing.T) {
	for _, side := range []string{"right", "down"} {
		var split asked
		r := openSet(t, aPhone, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
			split = ask(b, "split-window", map[string]any{"window_id": "w3", "name": "third"}, func() {
				b.Panes = append(b.Panes, dc.WindowRow{ID: "w3", DisplayName: "third"})
			})
		})
		r.a.SetTab(phone.TabTerminal)
		r.until("key bar", func() bool { return r.onScreen("Terminal build") })
		r.settle()
		name := "Split pane " + side
		before := r.box(name)
		r.tap("Next key page")
		r.tap("Previous key page")
		if now := r.box(name); now != before || now.W < 44 || now.H < 44 {
			t.Fatalf("%s moved or shrank: %v to %v", name, before, now)
		}
		r.tap(name)
		if got := split.next(r); got["window"] != "w1" || got["side"] != side {
			t.Fatal(got)
		}
		r.until("new pane", func() bool { return r.onScreen("Terminal third") })
		r.noAgents()
	}
}

func TestSwitchKeepsTheKeyBarInPlace(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	var boxes []ui.Rect
	names := []string{"Esc", "Ctrl", "Right", "Actions", "Keyboard"}
	for _, name := range names {
		boxes = append(boxes, r.box(name))
	}
	r.tap("shell")
	r.until("shell", func() bool { return r.onScreen("Terminal shell") })
	for i, name := range names {
		if now := r.box(name); now != boxes[i] {
			t.Errorf("%s moved from %v to %v", name, boxes[i], now)
		}
	}
}
