package phone_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// TestKeyboardOnlyWhenAsked: a screen opens without the keyboard. The new agent
// is ready for text, and a search that the person tapped is too.
func TestKeyboardOnlyWhenAsked(t *testing.T) {
	onEach(t, func(t *testing.T, r *rig, _ device) {
		name := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
		if on, _ := r.TextInputActive(); on && !strings.HasPrefix(name, "new") && name != "find" && name != "actions" && name != "pane_search" {
			t.Errorf("the keyboard opens: %q", r.Texts())
		}
	})
}

const (
	leftPane  = "Terminal auth-refresh"
	rightPane = "Terminal shell"
)

func (r *barRig) typing() bool { on, _ := r.TextInputActive(); return on }

func (r *barRig) want(left, right string) {
	r.t.Helper()
	if a, b := r.b.Pane("w1").Got(), r.b.Pane("w2").Got(); a != left || b != right {
		r.t.Fatalf("the panes got %q and %q, want %q and %q", a, b, left, right)
	}
}

func twoPanes(t *testing.T) *barRig {
	t.Helper()
	r := openPane(t, aTablet, "w1")
	r.box(rightPane)
	return r
}

// TestTapOnAnotherPaneOnlyChoosesIt: the first tap on another pane chooses it
// and leaves the keyboard closed. A tap on the chosen pane opens it.
func TestTapOnAnotherPaneOnlyChoosesIt(t *testing.T) {
	r := twoPanes(t)
	r.press(rightPane)
	if r.typing() {
		t.Fatal("the first tap on another pane opens the keyboard")
	}
	r.Key(0, ui.KeyEnter)
	r.pass(time.Second)
	r.want("", "\r")
	r.press(rightPane)
	if !r.typing() {
		t.Fatal("a tap on the chosen pane does not open the keyboard")
	}
	r.Type("ls")
	r.want("", "\rls")
}

// TestBackTypesNothing: Back leaves a pane that takes the keys and sends no
// Escape to its program, which can stop an agent.
func TestBackTypesNothing(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	r.press(leftPane)
	r.Type("a")
	r.pass(time.Second)
	if got := r.got(); got != "a" {
		t.Fatalf("the pane got %q", got)
	}
	r.Back()
	r.pass(time.Second)
	r.Back()
	r.pass(time.Second)
	if _, still := r.AccessNamed(leftPane); still || r.got() != "a" {
		t.Errorf("the pane got %q, and the screen shows %q", r.got(), r.Texts())
	}
}

// TestKeyboardStaysClosed: a person who closed the keyboard gets it back only
// with a tap, whatever opens and closes in between.
func TestKeyboardStaysClosed(t *testing.T) {
	for name, after := range map[string]func(*barRig){
		"nothing": func(*barRig) {},
		"a menu": func(r *barRig) {
			r.press("Project menu")
			r.CloseMenu()
		},
		"the tray":     func(r *barRig) { r.press("Actions"); r.press("Actions") },
		"another pane": func(r *barRig) { r.press(rightPane) },
		"another tab":  func(r *barRig) { r.a.SetTab(phone.TabMore); r.pass(time.Second); r.a.SetTab(phone.TabTerminal) },
		"the lost link": func(r *barRig) {
			r.b.PaneErr = phone.Offline
			r.a.Redraw()
			r.pass(time.Second)
			r.b.PaneErr = ""
			r.a.Redraw()
		},
		"a turn":  func(r *barRig) { r.Resize(1032, 1376); r.pass(time.Second); r.Resize(1376, 1032) },
		"the app": func(r *barRig) { r.a.SetAway(true); r.pass(time.Second); r.a.SetAway(false) },
	} {
		t.Run(name, func(t *testing.T) {
			r := twoPanes(t)
			r.press(leftPane)
			r.keyboard(true)
			if !r.typing() {
				t.Fatal("a tap does not open the keyboard")
			}
			r.keyboard(false)
			after(r)
			r.pass(time.Second)
			if r.typing() {
				t.Fatal("the keyboard comes back")
			}
			for range 2 {
				r.press("Keyboard")
				r.pass(time.Second)
				if r.typing() {
					return
				}
			}
			t.Fatal("the Keyboard key does not open the keyboard again")
		})
	}
}

// TestLeavingTheAppStopsTheTyping: the keyboard is not there when the person
// comes back to the app with it open, in a pane and in a text box.
func TestLeavingTheAppStopsTheTyping(t *testing.T) {
	r := twoPanes(t)
	r.press(leftPane)
	r.keyboard(true)
	r.a.SetAway(true)
	r.pass(time.Second)
	if r.typing() {
		t.Error("the pane still takes text")
	}
	r.Key(0, ui.KeyEnter)
	r.want("\r", "")
	n := open(t, aPhone)
	n.b.AnswerStarts()
	n.tap("New")
	if on, _ := n.TextInputActive(); !on {
		t.Fatal("the new agent is not ready for text")
	}
	n.a.SetAway(true)
	n.settle()
	if on, _ := n.TextInputActive(); on {
		t.Error("the text box still takes text")
	}
}

// TestScrollOnPaneKeepsTheKeyboardAway: a finger that scrolls the history must
// not cover it with the keyboard.
func TestScrollOnPaneKeepsTheKeyboardAway(t *testing.T) {
	r := twoPanes(t)
	at := r.at(leftPane)
	r.finger(ui.TouchBegan, at)
	for range 10 {
		at.Y += 10
		r.finger(ui.TouchMoved, at)
	}
	r.finger(ui.TouchEnded, at)
	r.pass(time.Second)
	if r.typing() {
		t.Fatal("a scroll on a pane opens the keyboard")
	}
}

// TestLayoutChangesKeepTheKeyboard: the open keyboard leaves less room, so the
// panes are laid out again. That and a turn must not close the keyboard.
func TestLayoutChangesKeepTheKeyboard(t *testing.T) {
	r := twoPanes(t)
	r.press(rightPane)
	r.press(rightPane)
	r.keyboard(true)
	for i, size := range [][2]float32{{1376, 1032}, {1032, 1376}, {1376, 1032}} {
		r.Resize(size[0], size[1])
		r.pass(time.Second)
		if !r.typing() {
			t.Fatalf("size %v closes the keyboard", size)
		}
		r.Type("abc"[i : i+1])
	}
	r.want("", "abc")
}

// TestKeyboardStaysWhenThePaneGoes: a pane goes while the person types in it.
// The next pane takes the keyboard in the same frame.
func TestKeyboardStaysWhenThePaneGoes(t *testing.T) {
	for _, d := range devices {
		r := openPane(t, d, "w2")
		r.press(rightPane)
		r.pass(time.Second)
		if !r.typing() {
			r.press(rightPane)
		}
		r.keyboard(true)
		r.press("Close shell")
		for i := range 80 {
			if !r.typing() {
				t.Fatalf("%s: the keyboard goes in frame %d: %q", d.name, i, r.Texts())
			}
			r.pass(16 * time.Millisecond)
		}
		if _, ok := r.AccessNamed(rightPane); ok {
			t.Fatalf("%s: the pane is still there", d.name)
		}
		r.Type("ls")
		r.want("ls", "")
	}
}

// TestAPhoneOnItsSideShowsTheTerminal: with the keyboard open, a phone on its
// side keeps rows of the terminal and its whole width.
func TestAPhoneOnItsSideShowsTheTerminal(t *testing.T) {
	d := device{name: "side", w: 852, h: 393, right: 44, bottom: 21, left: 44}
	r := openPane(t, d, "w2", func(b *phonetest.Backend) { b.Screen = "$ " })
	r.a.Set(func(s *phone.Settings) { s.FitPanes = true })
	r.press(rightPane)
	r.SetInsets(d.top, d.right, 210, d.left)
	r.pass(time.Second)
	if f := r.b.Pane("w2").Term().Frame(); !r.typing() || f.Rows < 4 || f.Cols < 70 {
		t.Fatalf("typing %v in %d columns and %d rows: %q", r.typing(), f.Cols, f.Rows, r.Texts())
	}
}

// TestHalfFoldedDevice: on a device that stands like a laptop the terminal ends
// at the fold, and the keys and the actions are under it. The keyboard comes
// into the lower part and does not change the terminal.
func TestHalfFoldedDevice(t *testing.T) {
	const fold = 421
	d := device{name: "fold", w: 701, h: 841, top: 24, bottom: 20}
	r := openPane(t, d, "w2", func(b *phonetest.Backend) {
		b.Screen = "$ "
		b.Fold = phone.Fold{Posture: appui.Tabletop, Hinge: appui.Rect{Y: fold, W: d.w}, Separating: true}
	})
	r.a.Set(func(s *phone.Settings) { s.KeyBar, s.FitPanes = phone.KeyBarAuto, true })
	r.pass(time.Second)
	end := func() float32 { b := r.box(rightPane); return b.Y + b.H }
	half := r.b.Fold
	r.b.Change(func() { r.b.Fold = phone.Fold{} })
	r.a.Redraw()
	r.pass(time.Second)
	if _, ok := r.AccessNamed("Esc"); ok || end() < d.h-60 {
		t.Fatalf("open flat, the terminal ends at %v: %q", end(), r.Texts())
	}
	r.b.Change(func() { r.b.Fold = half })
	r.a.Redraw()
	r.pass(time.Second)
	rows := r.b.Pane("w2").Term().Frame().Rows
	if y := end(); y > fold || y < fold-40 || r.box("Esc").Y < fold || r.box("Split right").Y < fold {
		t.Fatalf("the terminal ends at %v, Esc is at %v, the actions at %v", y, r.box("Esc"), r.box("Split right"))
	}
	for _, scale := range []float32{1.3, 1.8} {
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.pass(time.Second)
		if b := r.box("Split right"); b.Y < fold || b.H < 44 || b.Y+b.H > d.h-d.bottom {
			t.Fatalf("text at %v: the first action is at %v", scale, b)
		}
	}
	r.SetPreferences(ui.Preferences{TextScale: 1})
	r.pass(time.Second)
	r.press(rightPane)
	r.keyboard(true)
	if y := end(); !r.typing() || y > fold || y < fold-40 || r.b.Pane("w2").Term().Frame().Rows != rows {
		t.Fatalf("typing %v, the terminal ends at %v with %d rows, before %d", r.typing(), y, r.b.Pane("w2").Term().Frame().Rows, rows)
	}
	if _, ok := r.AccessNamed("Split right"); ok {
		t.Fatal("the actions cover the terminal while the person types")
	}
}

// TestKeyboardKeyTypesIntoTheChosenPane: with two panes, the Keyboard key opens
// the keyboard for the chosen one.
func TestKeyboardKeyTypesIntoTheChosenPane(t *testing.T) {
	r := twoPanes(t)
	r.press(rightPane)
	r.press("Keyboard")
	if !r.typing() {
		t.Fatal("the Keyboard key does not open the keyboard")
	}
	r.Type("ls")
	r.want("", "ls")
}

// TestKeyboardMovesThePageAsOne: the pane and the keys go with the keyboard in
// steps and keep their distance. The program in the pane gets one new size.
func TestKeyboardMovesThePageAsOne(t *testing.T) {
	for _, d := range devices {
		r := openPane(t, d, "w2")
		r.a.Set(func(s *phone.Settings) { s.FitPanes = true })
		if d.name == aTablet.name {
			r.a.SetTab(phone.TabTerminal)
			r.pass(time.Second)
			r.press("Terminal shell")
		}
		r.press("Terminal shell")
		r.pass(time.Second)
		gap := func() float32 { b := r.box("Terminal shell"); return r.box("Keyboard").Y - b.Y - b.H }
		rest := gap()
		for _, low := range []float32{300, d.bottom} {
			tops, sizes := map[float32]bool{}, map[int]bool{}
			r.SetInsets(d.top, d.right, low, d.left)
			for i := range 40 {
				if n := gap(); max(n-rest, rest-n) > 0.5 {
					t.Errorf("%s, keyboard %v, frame %d: the keys are %v from the pane, at rest %v", d.name, low, i, n, rest)
				}
				tops[r.box("Keyboard").Y] = true
				sizes[r.b.Pane("w2").Term().Frame().Rows] = true
				r.pass(16 * time.Millisecond)
			}
			if len(tops) < 6 || len(sizes) != 2 {
				t.Errorf("%s, keyboard %v: %d places and %d sizes", d.name, low, len(tops), len(sizes))
			}
		}
	}
}

// TestKeyboardStaysWithAMenu: a person who types opens a menu and closes it, and
// types on. On a tablet the keyboard stays all the time. On a phone the menu is
// a sheet, and the keyboard is there again after it.
func TestKeyboardStaysWithAMenu(t *testing.T) {
	for _, c := range []struct {
		device
		button, row string
	}{{aTablet, "Menu of shell", "Paste"}, {aTablet, "Project menu", "Files"}, {aPhone, "Pane menu", "Paste"}, {aPhone, "Other terminals, web", "Close"}} {
		t.Run(c.name+" "+c.button, func(t *testing.T) {
			r := openPane(t, c.device, "w2")
			r.until(rightPane, func() bool { return r.named(rightPane) })
			r.press(rightPane)
			r.pass(time.Second)
			if !r.typing() {
				r.press(rightPane)
			}
			r.keyboard(true)
			r.press(c.button)
			for i := range 60 {
				if c.device == aTablet && !r.typing() {
					t.Fatalf("the keyboard goes in frame %d of the menu", i)
				}
				r.pass(16 * time.Millisecond)
			}
			if !r.named(c.row) {
				t.Fatalf("the menu does not show %s: %q", c.row, r.Texts())
			}
			r.Back()
			r.pass(time.Second)
			if r.named(c.row) {
				t.Fatal("Back does not close the menu")
			}
			if !r.typing() {
				t.Fatal("the keyboard does not come back")
			}
			r.Type("ls")
			if got := r.b.Pane("w2").Got(); !strings.HasSuffix(got, "ls") {
				t.Fatalf("the terminal got %q after the menu", got)
			}
		})
	}
}

// TestKeyboardComesBackAfterAMenu: on a phone a menu is a sheet and takes the
// keyboard away. When it closes, the pane that had the keyboard gets it back. The
// keyboard can still go away when a menu closes at once, and then it comes back
// from there.
func TestKeyboardComesBackAfterAMenu(t *testing.T) {
	d := aPhone
	opens := func(t *testing.T) *barRig {
		r := openPane(t, d, "w1")
		r.press(leftPane)
		r.keyboard(true)
		if !r.typing() {
			t.Fatal("a tap does not open the keyboard")
		}
		r.press("Pane menu")
		if r.typing() {
			t.Fatal("the menu leaves the keyboard open")
		}
		return r
	}
	low := func(r *barRig, bottom float32, wait time.Duration) {
		r.SetInsets(d.top, d.right, bottom, d.left)
		r.pass(wait)
	}
	t.Run("slow", func(t *testing.T) {
		r := opens(t)
		r.keyboard(false)
		r.Back()
		r.pass(300 * time.Millisecond)
		r.keyboard(true)
		if !r.typing() {
			t.Fatalf("the keyboard does not come back: %q", r.Texts())
		}
	})
	t.Run("at once", func(t *testing.T) {
		r := opens(t)
		r.Back()
		r.pass(100 * time.Millisecond)
		low(r, d.bottom, 400*time.Millisecond)
		if !r.typing() {
			t.Fatal("the pane loses the keyboard that is on its way back")
		}
		r.keyboard(true)
		if !r.typing() {
			t.Fatal("the keyboard came back, and the pane does not take the keys")
		}
	})
	t.Run("never", func(t *testing.T) {
		r := opens(t)
		r.Back()
		r.pass(100 * time.Millisecond)
		low(r, d.bottom, 1500*time.Millisecond)
		if r.typing() {
			t.Fatal("a pane without a keyboard still waits for text")
		}
	})
}

func TestKeyboardPanesKeepThePromptAndFocus(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	r.press("Keyboard")
	r.keyboard(true)
	r.pass(time.Second)
	r.Type("a")
	first := r.box(leftPane)
	tab, ok := r.AccessByRole(ui.RoleTab, "shell")
	if !ok || tab.Bounds.W < 44 || tab.Bounds.W+1 < tab.UnclippedBounds.W {
		t.Errorf("The shell tab shows %v of %v", tab.Bounds, tab.UnclippedBounds)
	}
	r.press("shell")
	r.pass(time.Second)
	if !r.typing() {
		t.Fatal("The keyboard closed.")
	}
	r.Type("b")
	next := r.box(rightPane)
	if now, ok := r.AccessByRole(ui.RoleTab, "shell"); !ok || now.Bounds.X != tab.Bounds.X {
		t.Errorf("The shell tab moved from %v to %v", tab.Bounds, now.Bounds)
	}
	if next.Y != first.Y || first.Y > aPhone.top+64 {
		t.Errorf("first pane at %v, next pane at %v", first, next)
	}
	r.want("a", "b")
}

func TestPaneRoundTripWithCtrl(t *testing.T) {
	r := openPane(t, aPhone, "w1")
	r.press("Keyboard")
	r.keyboard(true)
	r.press("Ctrl")
	cursor := r.b.Pane("w1").Term().Frame().Cursor
	r.press("shell")
	r.Type("b")
	r.pass(time.Second)
	r.press("auth-refresh")
	r.pass(time.Second)
	now := r.b.Pane("w1").Term().Frame().Cursor
	if !r.typing() || cursor == nil || now == nil || cursor.X != now.X || cursor.Y != now.Y {
		t.Fatalf("The cursor changed from %v to %v. The keyboard is open %v.", cursor, now, r.typing())
	}
	if key, ok := r.AccessNamed("Ctrl"); !ok || key.Description != "On for the next key" {
		t.Fatalf("Ctrl says %q.", key.Description)
	}
	r.Type("a")
	r.Type("a")
	r.pass(time.Second)
	r.want("\x01a", "b")
}
