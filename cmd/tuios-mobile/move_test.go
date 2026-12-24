//go:build mygo0

package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const sizeLoop = `o=; for i in $(seq 150); do s=$(stty size); [ "$s" = "$o" ] || echo "grid $s."; o=$s; sleep 0.02; done`

type typist struct {
	*live
	on       bool
	changes  int
	blank    []string
	marks    []string
	watching bool
	w, h     float32
	last     time.Time
}

func (y *typist) frame() {
	now := time.Now()
	if !y.last.IsZero() {
		y.tt.Advance(min(now.Sub(y.last), 40*time.Millisecond))
	}
	y.last = now
	y.tt.Frame()
	if on, _ := y.tt.TextInputActive(); on != y.on {
		y.on = on
		y.changes++
		low := float32(0)
		if on {
			low = 300
		}
		y.tt.SetInsets(0, 0, low, 0)
	}
	if y.watching && !slices.ContainsFunc(y.marks, func(m string) bool { return y.shows(m) }) {
		y.blank = append(y.blank, strings.Join(y.tt.Texts(), " | "))
	}
}

func (y *typist) shows(s string) bool {
	return slices.ContainsFunc(y.tt.Texts(), func(t string) bool { return strings.Contains(t, s) })
}

func (y *typist) wait(what string, ok func() bool) {
	y.t.Helper()
	for end := time.Now().Add(liveWait); !ok(); time.Sleep(4 * time.Millisecond) {
		if time.Now().After(end) {
			y.shot("failed")
			y.t.Fatalf("never: %s. The screen: %q", what, y.tt.Texts())
		}
		y.frame()
	}
}

func (y *typist) rest(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
		y.frame()
	}
}

func (y *typist) tap(label string) {
	y.t.Helper()
	y.wait(label+" is on the screen", func() bool { return y.tt.HasText(label) })
	r, ok := y.tt.Find(label)
	if !ok {
		a, found := y.tt.Access(label)
		if !found {
			y.t.Fatalf("no %s: %q", label, y.tt.Texts())
		}
		r = a.Bounds
	}
	y.touch(r.X+r.W/2, r.Y+r.H/2)
}

func (y *typist) touch(px, py float32) {
	y.tt.FingerDown(px, py)
	y.rest(30 * time.Millisecond)
	y.tt.FingerUp(px, py)
	y.rest(30 * time.Millisecond)
}

func (y *typist) text(window string) string {
	y.t.Helper()
	if s, err := y.cli("capture-pane", window, "-s", liveSession, "--scrollback"); err != nil {
		y.shot("lost")
		l, _ := y.cli("list-windows", "-s", liveSession)
		y.t.Fatalf("no text of %s: %s\n%s", window, s, l)
	}
	return y.must("capture-pane", window, "-s", liveSession, "--scrollback")
}

func (y *typist) say(window, text string) {
	y.t.Helper()
	if _, err := y.b.Do(y.machine, "send-text", map[string]any{"session": liveSession, "window": window, "text": text, "submit": true}); err != nil {
		y.t.Fatal(err)
	}
}

func (y *typist) keyboard(want string) {
	y.t.Helper()
	if y.changes != 0 || !y.on {
		y.shot("keyboard")
		y.t.Fatalf("%s: the keyboard is open: %v, after %d changes. Want it open, with no change", want, y.on, y.changes)
	}
}

func (y *typist) typed(window, word string) {
	y.t.Helper()
	y.tt.Type("echo " + word)
	y.tt.Key(0, ui.KeyEnter)
	y.wait(window+" gets the text", func() bool { return strings.Contains(y.text(window), "\n"+word) })
}

func startTypist(t *testing.T, w, h int, panes ...string) *typist {
	t.Helper()
	y := &typist{live: startLive(t, w, h), w: float32(w), h: float32(h)}
	for _, p := range panes {
		name, ws, _ := strings.Cut(p, "@")
		n := 0
		if ws != "" {
			n = int(ws[0] - '0')
		}
		y.newPane(name, n)
		y.say(name, "echo mark-"+name)
	}
	for _, id := range y.others() {
		y.must("close-window", id, "-s", liveSession)
	}
	y.tap(liveSession)
	return y
}

func (y *typist) others() []string {
	return slices.DeleteFunc(y.rows(), func(w string) bool { return slices.Contains([]string{"alpha", "beta", "far", "deep"}, w) })
}

func (y *typist) titled(name string) bool { return slices.Contains(y.tt.Texts(), name) }

func (y *typist) open(name string) {
	y.t.Helper()
	if y.w < 600 {
		y.tap(name)
		y.wait(name+" opens", func() bool { return y.shows("mark-" + name) })
		y.touch(200, y.h/2)
	} else {
		y.wait(name+" shows", func() bool { return y.shows("mark-" + name) })
		y.rest(400 * time.Millisecond)
		r, _ := y.tt.Find(name)
		y.touch(r.X+40, r.Y+110)
		y.touch(r.X+40, r.Y+110)
	}
	y.wait("the keyboard opens", func() bool { return y.on })
	y.rest(900 * time.Millisecond)
	y.changes = 0
}

func grids(text string) []string {
	return regexp.MustCompile("grid [0-9]+ [0-9]+").FindAllString(text, -1)
}

var moveSizes = map[string][2]int{"phone": {393, 852}, "tablet": {1280, 800}}

// TestTheKeyboardStaysWhenAPaneCloses ends the shell of the open pane with
// ctrl+d while the keyboard is open, and types on without a tap. The next pane
// comes at once, takes the keys, gets one new size at most and never leaves the
// screen blank. A key typed before it comes goes to no pane.
func TestTheKeyboardStaysWhenAPaneCloses(t *testing.T) {
	for kind, size := range moveSizes {
		t.Run(kind, func(t *testing.T) {
			y := startTypist(t, size[0], size[1], "alpha", "beta")
			y.open("alpha")
			y.say("beta", sizeLoop)
			y.rest(500 * time.Millisecond)
			was := len(grids(y.text("beta")))
			y.marks, y.watching = []string{"mark-alpha", "grid "}, true
			y.tt.Key(ui.Ctrl, ui.KeyD)
			start := time.Now()
			for !y.shows("The pane alpha closed.") && time.Since(start) < liveWait {
				y.tt.Type("z")
				y.frame()
				time.Sleep(4 * time.Millisecond)
			}
			y.wait("the app goes to beta", func() bool { return !y.titled("alpha") && y.shows("grid ") })
			t.Logf("alpha is gone after %d ms", time.Since(start).Milliseconds())
			y.rest(300 * time.Millisecond)
			y.shot("beta")
			y.rest(1200 * time.Millisecond)
			y.keyboard("the shell ended")
			if len(y.blank) > 0 {
				t.Errorf("%d blank frames, the first: %s", len(y.blank), y.blank[0])
			}
			if got := grids(y.text("beta")); len(got)-was > 1 {
				t.Errorf("beta got %d new sizes, want one at most: %v", len(got)-was, got)
			}
			y.watching = false
			y.typed("beta", "landed")
			if s := y.text("beta"); strings.Contains(s, "zz") {
				t.Errorf("beta got keys typed at alpha: %s", s)
			}
			y.keyboard("text typed in beta")
		})
	}
}

// TestTheKeyboardStaysWhenAnotherDeviceClosesThePane closes the open pane from
// outside, first with a pane beside it and then as the last of its workspace.
func TestTheKeyboardStaysWhenAnotherDeviceClosesThePane(t *testing.T) {
	for kind, size := range moveSizes {
		t.Run(kind, func(t *testing.T) {
			y := startTypist(t, size[0], size[1], "alpha", "beta", "far@3", "deep@5")
			y.open("alpha")
			y.marks, y.watching = []string{"mark-"}, true
			for _, step := range [][2]string{{"alpha", "beta"}, {"beta", "far"}, {"far", "deep"}} {
				if _, err := y.b.Do(y.machine, "close-window", map[string]any{"session": liveSession, "window": step[0]}); err != nil {
					t.Fatal(err)
				}
				y.wait(step[1]+" comes", func() bool { return y.shows("mark-"+step[1]) && !y.titled(step[0]) })
				y.rest(600 * time.Millisecond)
				y.shot(step[1])
				y.keyboard(step[0] + " closed")
				y.typed(step[1], "in-"+step[1])
				y.rest(2500 * time.Millisecond)
			}
			if len(y.blank) > 0 {
				t.Errorf("%d blank frames, the first: %s", len(y.blank), y.blank[0])
			}
			y.keyboard("the last text")
		})
	}
}

func (y *typist) rows() []string {
	ws, err := y.b.Windows(y.machine, liveSession)
	if err != nil {
		y.t.Fatal(err)
	}
	var ids []string
	for _, w := range ws {
		name := w.DisplayName
		if !slices.Contains([]string{"alpha", "beta", "far", "deep"}, name) {
			name = w.ID
		}
		ids = append(ids, name)
	}
	return ids
}

// TestTheKeyboardStaysForANewPane splits the open pane, opens a new one and
// closes one from the menu, all with the keyboard open. The new pane takes the
// keys without a tap.
func TestTheKeyboardStaysForANewPane(t *testing.T) {
	for kind, size := range moveSizes {
		t.Run(kind, func(t *testing.T) {
			y := startTypist(t, size[0], size[1], "alpha")
			y.open("alpha")
			before := y.rows()
			y.tap("Split")
			y.keyboard("the menu opened")
			y.rest(300 * time.Millisecond)
			y.shot("menu")
			y.tap("Right")
			var made string
			y.wait("the new pane comes", func() bool {
				for _, id := range y.rows() {
					if !slices.Contains(before, id) {
						made = id
					}
				}
				return made != ""
			})
			y.rest(1500 * time.Millisecond)
			y.shot("split")
			y.keyboard("the pane split")
			y.typed(made, "fresh")
			y.keyboard("text typed in the new pane")
			if s := y.text("alpha"); strings.Contains(s, "fresh") {
				t.Errorf("alpha got the text: %s", s)
			}
			before = y.rows()
			y.tap("Actions")
			y.rest(300 * time.Millisecond)
			y.shot("tray")
			y.keyboard("the tray opened")
			y.tap("New pane")
			made = ""
			y.wait("one more pane comes", func() bool {
				for _, id := range y.rows() {
					if !slices.Contains(before, id) {
						made = id
					}
				}
				return made != ""
			})
			y.rest(1500 * time.Millisecond)
			y.shot("new")
			y.keyboard("a new pane opened")
			y.typed(made, "newest")
			y.tap("Actions")
			y.tap("Close pane")
			y.rest(300 * time.Millisecond)
			y.shot("sure")
			y.keyboard("the app asks")
			r, ok := y.tt.Access("Close the pane")
			if !ok {
				t.Fatalf("no button: %q", y.tt.Texts())
			}
			y.touch(r.Bounds.X+r.Bounds.W/2, r.Bounds.Y+r.Bounds.H/2)
			y.wait("the pane closes", func() bool { return !slices.Contains(y.rows(), made) })
			y.rest(800 * time.Millisecond)
			y.keyboard("the pane closed")
			y.tt.Type("echo back")
			y.tt.Key(0, ui.KeyEnter)
			y.wait("a pane gets the text", func() bool { return y.shows("\nback") })
		})
	}
}
