package phone_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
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
		b.Machines[0].State.Items = slices.DeleteFunc(b.Machines[0].State.Items, func(it dc.AttentionItem) bool { return it.Window == window })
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
	b := r.box(name)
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
		for _, c := range [][2]string{{"Actions", "Split right"}, {"Prefix", "Split right"}, {"Arrows", "up"}} {
			r.press(c[0])
			r.pass(time.Second)
			if top := r.box(c[1]).Y; end() > top {
				t.Errorf("keyboard %v, %s: the terminal ends at %v, under the tray at %v", up, c[0], end(), top)
			}
			if size() != was {
				t.Errorf("keyboard %v, %s: the pane is %v now, it was %v", up, c[0], size(), was)
			}
		}
		r.press("Arrows")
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
	r.press("ctrl")
	r.Type("a")
	r.Type("a")
	r.pass(time.Second)
	r.press("ctrl")
	r.press("ctrl")
	if i, _ := r.AccessNamed("ctrl"); i.Description != "Locked" {
		t.Errorf("a locked key says %q", i.Description)
	}
	r.Type("b")
	r.Type("b")
	r.pass(time.Second)
	r.press("ctrl")
	r.Type("c")
	if got := r.got(); got != "\x01a\x02\x02c" {
		t.Fatalf("the pane got %q", got)
	}
}

// TestArrowKeyDrag: a drag on the arrow key sends the arrow of its direction
// at once and again while the finger stays, and opens no tray.
func TestArrowKeyDrag(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	at := r.at("Arrows")
	up := ui.Point{X: at.X, Y: at.Y - 20}
	r.finger(ui.TouchBegan, at)
	r.finger(ui.TouchMoved, up)
	if got := r.got(); got != "\x1b[A" {
		t.Fatalf("a drag up sent %q", got)
	}
	r.pass(500 * time.Millisecond)
	if got := r.got(); !strings.HasPrefix(got, "\x1b[A\x1b[A") {
		t.Fatalf("a held drag sent %q", got)
	}
	r.finger(ui.TouchEnded, up)
	sent := r.got()
	r.pass(time.Second)
	if _, open := r.AccessNamed("up"); r.got() != sent || open {
		t.Fatalf("after the finger lifted the pane got %q, the tray shows: %v", r.got(), open)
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
	r.press("left")
	r.pass(time.Second)
	if got := r.got(); got != "\x1b[D" {
		t.Fatalf("a tap sent %q", got)
	}
	at := r.at("left")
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
			keys := []string{"esc", "tab", "ctrl", "ctrl", "alt", "alt", "Actions", "Paste", "Actions", "Prefix", "Back to the actions", "Prefix", "Enlarge", "Actions", "Actions"}
			if d.name == aPhone.name {
				keys = append(keys, "Arrows")
			}
			for _, key := range append(keys, "left", "right", "up", "down") {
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
			r.press("esc")
			typing("another key", "esc", false)
			r.press("Keyboard")
			typing("the key opens it again", "Keyboard", true)
		})
	}
}

// TestKeyBarOrder: the bar draws the keys in the saved order. A key that the
// saved order does not name goes last, and an unknown name does nothing.
func TestKeyBarOrder(t *testing.T) {
	r := openPane(t, aTablet, "w1")
	r.a.Set(func(s *phone.Settings) { s.KeyOrder = []string{"send:ctrl+c", "gone", "send:tab"} })
	r.pass(time.Second)
	last := float32(0)
	for _, k := range []string{"^C", "tab", "esc", "ctrl", "alt"} {
		at := r.box(k)
		if at.X <= last {
			t.Fatalf("%s is at %v after %v", k, at.X, last)
		}
		last = at.X
	}
}

// TestStopWorksOnlyWhileTheAgentWorks: Stop sends Escape to an agent that
// works. A pane without an agent has no agent keys.
func TestStopWorksOnlyWhileTheAgentWorks(t *testing.T) {
	stop := func(window string) (shows, on bool, r *barRig) {
		r = openPane(t, aPhone, window)
		i, ok := r.AccessNamed("Stop")
		return ok, ok && !i.Disabled, r
	}
	if shows, on, _ := stop("w1"); !shows || on {
		t.Errorf("an agent that waits: Stop shows %v, works %v", shows, on)
	}
	if shows, _, _ := stop("w2"); shows {
		t.Error("a shell has Stop")
	}
}
