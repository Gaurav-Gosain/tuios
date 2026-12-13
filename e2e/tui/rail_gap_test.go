package tuie2e

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func railGapConfig(position string, width int) string {
	return "[appearance.sidebar]\nenabled = true\nposition = \"" + position + "\"\nwidth = " + strconv.Itoa(width) + "\n"
}

func railGap(s tuitest.Screen, position string) (gap int, far bool, err error) {
	cols, rows := s.Size()
	for y := range rows {
		line := []rune(s.Line(y))
		left := railRuneAt(line, '╭', 0)
		if left < 0 {
			continue
		}
		right := railRuneAt(line, '╮', left)
		if right < 0 {
			continue
		}
		if position == "right" {
			rule := railRuneAt(line, '│', right)
			if rule < 0 {
				return 0, false, fmt.Errorf("no rail rule right of the pane on row %d", y)
			}
			return rule - right - 1, left == 0, nil
		}
		rule := -1
		for x := left - 1; x >= 0; x-- {
			if line[x] == '│' {
				rule = x
				break
			}
		}
		if rule < 0 {
			return 0, false, fmt.Errorf("no rail rule left of the pane on row %d", y)
		}
		return left - rule - 1, right == min(len(line), cols)-1, nil
	}
	return 0, false, fmt.Errorf("no pane on the screen")
}

func railRuneAt(line []rune, r rune, from int) int {
	for x := max(from, 0); x < len(line); x++ {
		if line[x] == r {
			return x
		}
	}
	return -1
}

func waitNoRailGap(t *testing.T, term *tuitest.Terminal, position, what string) {
	t.Helper()
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		gap, far, err := railGap(s, position)
		return err == nil && far && gap == 0
	}, uiTimeout); err != nil {
		gap, far, gerr := railGap(term.Screen(), position)
		saveArtifact(t, term, artifactDir(t), "gap")
		t.Fatalf("%s: gap %d, tiled %v, read error %v: %v\n%s", what, gap, far, gerr, err, term.Snapshot())
	}
}

func startRailClient(t *testing.T, base, position string, width int) *tuitest.Terminal {
	t.Helper()
	home := filepath.Join(base, "config-"+position+"-"+strconv.Itoa(width))
	writeConfigIn(t, home, railGapConfig(position, width))
	term := startIn(t, base, startOpts{cols: 120, rows: 40, args: []string{"attach", "s"}, env: []string{"XDG_CONFIG_HOME=" + home}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╭") && strings.Contains(s.Text(), "sessions")
	}, bootTimeout); err != nil {
		t.Fatalf("client with a %d-column rail did not attach: %v\n%s", width, err, term.Snapshot())
	}
	return term
}

func newTiledRailSession(t *testing.T, base string) {
	t.Helper()
	if out, err := tuiosCLI(t, base, "new", "s", "--detach"); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "run-command", "-s", "s", "ToggleTiling"); err != nil {
		t.Fatalf("tile: %v\n%s", err, out)
	}
}

// A tiled pane meets the rail with no blank column between them, on every
// client of the session. Two clients with different rail widths share one
// layout: the panes leave room for the wider rail, so the narrower rail has to
// fill that room. When the client with the wider rail leaves, the session can
// keep its layout for a while, and the rail that stays still fills the room.
//
// How they could pass wrongly, and what stops it:
//   - a pane that is not tiled floats in the middle with blank columns on both
//     sides: every check first waits for the pane to touch the far edge.
//   - a check on the client that sets the layout only: both clients are read.
//   - a rail that fills the room on one edge only: the left rail runs the same
//     checks.
//   - a gap that opens only after the rail moves: the single-client test hides
//     and shows the rail and drags its edge with the panes tiled.
//
// NEGATIVE CONTROL: with GetSidebarWidth drawing the rail at the client's own
// width, the narrow client keeps an 8-column gap and the shared tests fail.
func TestRailFillsTheSharedReserve(t *testing.T) {
	for _, position := range []string{"right", "left"} {
		t.Run(position, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			writeConfig(t, base, railGapConfig(position, 30))
			newTiledRailSession(t, base)
			wide := startRailClient(t, base, position, 30)
			narrow := startRailClient(t, base, position, 22)
			dir := artifactDir(t)
			waitNoRailGap(t, wide, position, "the client with the wider rail")
			waitNoRailGap(t, narrow, position, "the client with the narrower rail")
			saveArtifact(t, narrow, dir, "narrow-shared")
			if err := wide.Close(); err != nil {
				t.Logf("close the wide client: %v", err)
			}
			if err := narrow.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "2 connected")
			}, uiTimeout); err != nil {
				t.Fatalf("the wide client did not leave: %v\n%s", err, narrow.Snapshot())
			}
			waitNoRailGap(t, narrow, position, "the narrower rail after the wider one left")
			saveArtifact(t, narrow, dir, "narrow-alone")
		})
	}
}

func TestRailGapStaysClosedWhenTheRailMoves(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	writeConfig(t, base, railGapConfig("right", 24))
	newTiledRailSession(t, base)
	term := startRailClient(t, base, "right", 24)
	dir := artifactDir(t)
	waitNoRailGap(t, term, "right", "the rail at start")

	toggle := func(what string) {
		if out, err := tuiosCLI(t, base, "run-command", "-s", "s", "Action", "prefix_toggle_sidebar"); err != nil {
			t.Fatalf("%s: %v\n%s", what, err, out)
		}
	}
	toggle("hide the rail")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		for y := range 40 {
			line := []rune(s.Line(y))
			if l := railRuneAt(line, '╭', 0); l == 0 && railRuneAt(line, '╮', l) == 119 {
				return true
			}
		}
		return false
	}, uiTimeout); err != nil {
		t.Fatalf("the pane did not take the full width with the rail hidden: %v\n%s", err, term.Snapshot())
	}
	toggle("show the rail")
	waitNoRailGap(t, term, "right", "the rail shown again")

	drag := func(from, to int) {
		t.Helper()
		events := []tuitest.MouseEvent{
			{Col: from, Row: 20, Button: tuitest.MouseLeft, Action: tuitest.MousePress},
			{Col: to, Row: 20, Button: tuitest.MouseLeft, Action: tuitest.MouseDrag},
			{Col: to, Row: 20, Button: tuitest.MouseLeft, Action: tuitest.MouseRelease},
		}
		for _, ev := range events {
			if err := term.SendMouse(ev); err != nil {
				t.Fatalf("drag the rail edge: %v", err)
			}
		}
	}
	drag(120-24, 120-31)
	waitNoRailGap(t, term, "right", "the rail dragged wider")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railRuneAt([]rune(s.Line(0)), '│', 0) == 120-31
	}, uiTimeout); err != nil {
		t.Fatalf("the rail did not take the dragged width: %v\n%s", err, term.Snapshot())
	}
	drag(120-31, 120-20)
	waitNoRailGap(t, term, "right", "the rail dragged narrower")
	saveArtifact(t, term, dir, "dragged")
}
