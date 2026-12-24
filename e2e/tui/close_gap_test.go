package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

type gapRig struct {
	term             *tuitest.Terminal
	near, base, mode string
	env              []string
}

func newGapRig(t *testing.T, over, mode string) *gapRig {
	t.Helper()
	g := &gapRig{mode: mode}
	startup := "\n[startup]\ntiled = true\nlayout = '" + mode + "'\n"
	if over == "trp" {
		near, env, _, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "")
		g.near, g.base, g.env = near, srv.base, env
		cfg := filepath.Join(xdgDir(near, "XDG_CONFIG_HOME"), "tuios", "config.toml")
		body, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfg, append(body, startup...), 0o600); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the far host never came up", bootTimeout, func() (bool, string) {
			h, out := farHost(t, near, env)
			return h.Status == "up", out
		})
	} else {
		base := t.TempDir()
		killDaemon(t, base)
		writeConfig(t, base, startup)
		g.near, g.base = base, base
		g.run(t, "new", "here", "--detach")
		g.run(t, "new", "work", "--detach")
	}
	out, err := tuiosCLI(t, g.near, "list-windows", "--json", "--session", "here")
	if err != nil {
		t.Fatalf("list-windows: %v\n%s", err, out)
	}
	r, _ := parseWindows(out)
	if out, err := tuiosCLI(t, g.near, "set-window", "-s", "here", "-w", r[0].ID, "--name", "herepane"); err != nil {
		t.Fatalf("set-window: %v\n%s", err, out)
	}
	g.leave(t)
	return g
}

func (g *gapRig) leave(t *testing.T) {
	t.Helper()
	if g.term != nil && g.env == nil {
		g.run(t, "switch-session", "-s", "work", "here")
	} else {
		if g.term != nil {
			_ = g.term.Close()
		}
		g.term = startIn(t, g.near, startOpts{cols: 160, rows: 48, animations: true, args: []string{"attach", "here"}, env: g.env})
	}
	if err := g.term.WaitForText("herepane", bootTimeout); err != nil {
		t.Fatalf("the client never showed the session here: %v\n%s", err, g.term.Snapshot())
	}
}

func (g *gapRig) enter(t *testing.T) {
	t.Helper()
	if g.env == nil {
		g.run(t, "switch-session", "-s", "here", "work")
		return
	}
	waitUntil(t, "the client never took the switch to the far session", bootTimeout, func() (bool, string) {
		out, err := trpCLI(t, g.near, g.env, "switch-session", "-s", "here", "far:work")
		return err == nil, out
	})
}

func (g *gapRig) run(t *testing.T, args ...string) {
	t.Helper()
	if out, err := tuiosCLI(t, g.base, args...); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func (g *gapRig) rects(t *testing.T, session string) []winRect {
	t.Helper()
	out, err := tuiosCLI(t, g.base, "list-windows", "--json", "--session", session)
	if err != nil {
		t.Fatalf("list-windows: %v\n%s", err, out)
	}
	r, _ := parseWindows(out)
	return r
}

func (g *gapRig) open(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		g.run(t, "new-window", name, "-s", "work", "--", "sleep", "600")
	}
}

func (g *gapRig) closeTwo(t *testing.T) {
	t.Helper()
	r := g.rects(t, "work")
	g.run(t, "close-window", "-s", "work", r[1].ID)
	g.run(t, "close-window", "-s", "work", r[2].ID)
}

func tilesFault(boxes []winRect, want int) string {
	if len(boxes) != want {
		return fmt.Sprintf("%d panes, want %d", len(boxes), want)
	}
	left, top, right, bottom := boxes[0].X, boxes[0].Y, 0, 0
	for i, b := range boxes {
		left, top = min(left, b.X), min(top, b.Y)
		right, bottom = max(right, b.X+b.Width), max(bottom, b.Y+b.Height)
		for _, o := range boxes[:i] {
			if geomOverlap(b, o) {
				return fmt.Sprintf("%+v is over %+v", b, o)
			}
		}
	}
	if right-left < 150 || bottom-top < 44 {
		return fmt.Sprintf("the panes reach from %d,%d to %d,%d only", left, top, right, bottom)
	}
	const gap = 3
	for y := top; y < bottom; y++ {
		free := 0
		for x := left; x < right; x++ {
			free++
			for _, b := range boxes {
				if covers(b, x, y) {
					free = 0
					break
				}
			}
			if free > gap {
				return fmt.Sprintf("no pane covers column %d of row %d", x, y)
			}
		}
	}
	return ""
}

func (g *gapRig) whole(t *testing.T, what string, panes int) {
	t.Helper()
	settled := func(when string) {
		t.Helper()
		waitUntil(t, what+", "+when+": the panes do not fill the layout", uiTimeout, func() (bool, string) {
			held := g.rects(t, "work")
			if f := tilesFault(held, panes); f != "" {
				return false, fmt.Sprintf("the daemon holds %+v: %s\n%s", held, f, g.term.Snapshot())
			}
			if g.mode == "scrolling" {
				return true, ""
			}
			shown := screenBoxes(g.term.Screen())
			f := tilesFault(shown, panes)
			return f == "", fmt.Sprintf("the screen shows %+v: %s\n%s", shown, f, g.term.Snapshot())
		})
	}
	defer func() {
		saveFrame(t, g.term, strings.ReplaceAll(t.Name()+" "+what, "/", "-"))
	}()
	settled("at first")
	name := strings.ReplaceAll(what, " ", "")
	held := g.rects(t, "work")
	g.run(t, "set-window", "-s", "work", "-w", held[0].ID, "--name", name)
	if g.mode != "scrolling" {
		if err := g.term.WaitForText(name, uiTimeout); err != nil {
			t.Fatalf("%s: the rename never reached the client: %v\n%s", what, err, g.term.Snapshot())
		}
	}
	settled("after the daemon sent its state again")
	t.Logf("%s: whole", what)
}

// TestTiledPanesLeaveNoHoles opens and closes panes of a tiled session from
// another process and checks that the panes fill the layout after it, both on
// the screen of the attached client and in the rectangles the daemon holds. No
// key is pressed: a key press makes the client send its layout, which hides the
// fault.
//
// The steps are two closes in a row, so the second lands in the slide of the
// first, closes and an open while the client shows another session, and closes
// right after the client is told to switch back.
//
// How it could pass wrongly, and what holds each case:
//   - The screen could be right only until the next state from the daemon,
//     which carries the daemon's rectangles. Each step renames a pane, waits
//     for the name on the screen, and checks again.
//   - The client could still be on the session when the panes change: the step
//     waits for a pane name that only the other session has.
//   - A pane could be missing from the screen with no hole, because another
//     pane covers it: the number of panes is checked.
//
// In scrolling mode panes are off the screen by design, so only the daemon's
// rectangles are checked there.
func TestTiledPanesLeaveNoHoles(t *testing.T) {
	for _, over := range []string{"local", "trp"} {
		for _, mode := range []string{"bsp", "master-stack", "scrolling"} {
			t.Run(over+"/"+mode, func(t *testing.T) {
				g := newGapRig(t, over, mode)
				g.enter(t)
				waitUntil(t, "the client never showed the session work", uiTimeout, func() (bool, string) {
					return !strings.Contains(g.term.Screen().Text(), "herepane"), g.term.Snapshot()
				})
				g.open(t, "p1", "p2", "p3", "p4")
				g.whole(t, "live opens", 5)
				g.closeTwo(t)
				g.whole(t, "live closes", 3)

				g.open(t, "p5", "p6")
				g.leave(t)
				g.closeTwo(t)
				g.enter(t)
				g.whole(t, "away closes", 3)

				g.leave(t)
				g.open(t, "p7")
				g.enter(t)
				g.whole(t, "away open", 4)

				g.leave(t)
				g.enter(t)
				g.closeTwo(t)
				g.whole(t, "switch closes", 2)
			})
		}
	}
}
