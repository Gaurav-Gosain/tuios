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
	now   time.Time
	verbs []string
}

func openPane(t *testing.T, d device, window string, prep ...func(*phonetest.Backend)) *barRig {
	t.Helper()
	r := &barRig{d: d, now: phonetest.Now}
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
	r.a.Now = func() time.Time { return r.now }
	r.a.Set(func(s *phone.Settings) { s.KeyBar = phone.KeyBarAlways })
	r.a.Open(phone.Route{Kind: phone.RoutePane, Machine: "devbox", Session: "web", Window: window, Title: "reader", Harness: "claude-code"}, false)
	r.pass(time.Second)
	return r
}

func (r *barRig) pass(d time.Duration) {
	r.now = r.now.Add(d)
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

// touchKey is less than the width of the keys that stay beside each page.
const touchKey = 28

// TestTheKeysOfAnAgent: the first keys are those of a shell, so that no key
// moves. Stop is there only while the agent works, and it sends Escape.
func TestTheKeysOfAnAgent(t *testing.T) {
	first := []string{"Esc", "Tab", "Ctrl", "Left", "Up", "Down", "Right"}
	for _, c := range []struct {
		name, window string
		works        bool
		then         []string
	}{
		{"a shell", "w2", false, []string{"Alt"}},
		{"an agent that waits", "w1", false, []string{"Mode", "Alt"}},
		{"an agent that works", "w1", true, []string{"Stop", "Mode", "Alt"}},
		{"an agent that works, on a small phone", "w1", true, []string{"Stop", "Mode", "Alt"}},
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
			for _, k := range append(slices.Clone(first), c.then...) {
				at := r.box(k)
				if at.X <= last {
					t.Errorf("%s is at %v after %v", k, at.X, last)
				}
				last = at.X
			}
			for _, k := range []string{"Mode", "Stop"} {
				if _, ok := r.AccessNamed(k); ok != slices.Contains(c.then, k) {
					t.Errorf("the bar has %s: %v", k, ok)
				}
			}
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
