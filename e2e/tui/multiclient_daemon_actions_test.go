package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type daState struct {
	Current int    `json:"current_workspace"`
	Focused string `json:"focused_window_id"`
	Windows []struct {
		ID        string `json:"window_id"`
		Workspace int    `json:"workspace"`
		Minimized bool   `json:"minimized"`
	} `json:"windows"`
}

func daRead(t *testing.T, base, sess string) daState {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-windows", "-s", sess, "--json")
	if err != nil {
		t.Fatalf("list-windows: %v\n%s", err, out)
	}
	var s daState
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("read list-windows: %v\n%s", err, out)
	}
	return s
}

func (s daState) win(id string) (ws int, min bool) {
	for _, w := range s.Windows {
		if w.ID == id {
			return w.Workspace, w.Minimized
		}
	}
	return 0, false
}

func (s daState) has(id string) (int, bool) {
	for i, w := range s.Windows {
		if w.ID == id {
			return i, true
		}
	}
	return 0, false
}

func daRun(t *testing.T, base, sess, action string) (routed bool) {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"session": sess, "command": action})
	out, err := tuiosCLI(t, base, "call", "run-command", string(params))
	if err != nil {
		t.Fatalf("run-command %s: %v\n%s", action, err, out)
	}
	var res struct {
		Routed bool `json:"routed"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("read run-command %s: %v\n%s", action, err, out)
	}
	return res.Routed
}

// TestDaemonActionRunsOnceWithATUIAttached (T1): with one TUI client on the
// session, run-command runs each batch A action in the daemon (routed
// false), the daemon's state changes by exactly that step, and the TUI draws
// it. The transcript goes to daemon-actions-t1.txt.
//
// How this could pass wrongly, written down first:
//   - The TUI could run the action and push, and the state still change: the
//     check is routed false, which only the daemon's own path answers.
//   - A step could already hold before it ran: each names a state the step
//     before did not have.
func TestDaemonActionRunsOnceWithATUIAttached(t *testing.T) {
	const sess = "da-t1"
	base := t.TempDir()
	writeConfig(t, base, "\n")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}
	term := attachIn(t, base, sess, startOpts{})
	newWindow(t, term)
	waitWindowCount(t, term, 2, "the second pane")
	var log strings.Builder
	s := daRead(t, base, sess)
	first, second := s.Windows[0].ID, s.Windows[1].ID
	fmt.Fprintf(&log, "start: current %d focused %s\n", s.Current, s.Focused)

	step := func(action, what string, ok func(daState) bool) {
		t.Helper()
		if daRun(t, base, sess, action) {
			t.Fatalf("%s: run-command answered routed true; the TUI ran it, not the daemon", action)
		}
		deadline := time.Now().Add(uiTimeout)
		for {
			s := daRead(t, base, sess)
			if ok(s) {
				fmt.Fprintf(&log, "%s: routed false, %s: current %d focused %s\n", action, what, s.Current, s.Focused)
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %s did not hold: current %d focused %s %+v", action, what, s.Current, s.Focused, s.Windows)
			}
			pause(t, "poll again", 100*time.Millisecond)
		}
	}
	step("select_window_1", "the first pane is focused", func(s daState) bool { return s.Focused == first })
	step("select_window_2", "the second pane is focused", func(s daState) bool { return s.Focused == second })
	step("minimize_window", "the second pane is minimized", func(s daState) bool { _, m := s.win(second); return m })
	step("restore_all", "the second pane is shown again", func(s daState) bool { _, m := s.win(second); return !m })
	step("select_window_2", "the second pane is focused again", func(s daState) bool { return s.Focused == second })
	step("send_to_workspace_2", "the second pane went to workspace 2, the view stayed", func(s daState) bool {
		ws, _ := s.win(second)
		return ws == 2 && s.Current == 1
	})
	waitWindowCount(t, term, 1, "the TUI after send_to_workspace_2")
	step("move_and_follow_2", "the first pane joined the second and the view followed", func(s daState) bool {
		ws, _ := s.win(first)
		ws2, _ := s.win(second)
		return ws == ws2 && s.Current == ws && s.Focused == first
	})
	waitWindowCount(t, term, 2, "the TUI on workspace 2")
	if !daRun(t, base, sess, "last_pane") {
		t.Fatalf("last_pane answered routed false; it stays the TUI's")
	}
	fmt.Fprintf(&log, "last_pane: routed true, the TUI's\n")
	step("select_window_2", "the second pane is focused here", func(s daState) bool { return s.Focused == second })
	step("break_pane", "the second pane is alone on a workspace of its own, shown", func(s daState) bool {
		ws1, _ := s.win(first)
		ws2, _ := s.win(second)
		return ws2 != ws1 && s.Current == ws2 && s.Focused == second
	})
	before := daRead(t, base, sess)
	was, _ := before.win(second)
	step("move_workspace_left", "the shown workspace moved left, past the first pane's", func(s daState) bool {
		ws1, _ := s.win(first)
		ws2, _ := s.win(second)
		return ws2 == was-1 && ws1 == was && s.Current == ws2
	})
	step("move_workspace_right", "and back right", func(s daState) bool {
		ws1, _ := s.win(first)
		ws2, _ := s.win(second)
		return ws2 == was && ws1 == was-1 && s.Current == ws2
	})
	step("close_workspace", "the second pane is closed, the first kept", func(s daState) bool {
		_, ok := s.has(second)
		return !ok && len(s.Windows) == 1
	})
	waitWindowCount(t, term, 1, "the TUI after close_workspace")

	if err := os.WriteFile(filepath.Join(artifactDir(t), "daemon-actions-t1.txt"), []byte(log.String()), 0o600); err != nil {
		t.Logf("write the transcript: %v", err)
	}
	alive(t, term, "after the daemon ran the batch")
}

// TestDaemonActionHeadlessThenAttach (T5): with no client, run-command runs
// send_to_workspace_2 in the daemon. A TUI that attaches after it draws the
// result in its first frames, and a push of its own (a new pane) does not
// put the moved pane back.
//
// How this could pass wrongly, written down first:
//   - The TUI could draw both panes and the count still read 1 if the second
//     were off screen: the daemon's list-windows names its workspace too.
//   - The TUI's push could undo the move after the check: the check runs
//     again after the TUI opened a pane and pushed.
func TestDaemonActionHeadlessThenAttach(t *testing.T) {
	const sess = "da-t5"
	base := t.TempDir()
	writeConfig(t, base, "\n")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "second"); err != nil {
		t.Fatalf("new-window: %v: %s", err, out)
	}
	second := windowIDByName(t, base, sess, "second")
	if daRun(t, base, sess, "send_to_workspace_2") {
		t.Fatalf("send_to_workspace_2 with no client answered routed true")
	}
	check := func(when string) {
		t.Helper()
		if ws, _ := daRead(t, base, sess).win(second); ws != 2 {
			t.Fatalf("%s: the second pane is on workspace %d, want 2", when, ws)
		}
	}
	check("after the headless send")
	term := attachIn(t, base, sess, startOpts{})
	waitWindowCount(t, term, 1, "the TUI's first frames: one pane on workspace 1")
	newWindow(t, term)
	waitWindowCount(t, term, 2, "a pane the TUI opened")
	check("after the TUI pushed")
	alive(t, term, "after the headless send")
}

// TestDaemonActionFromAPaneKeepsItsGrants (T6): a pane without the respond
// grant may not run a keymap action through run-command (refuseTapeTyping),
// and the promotion to the daemon must not open a way past that check. A
// pane with admin and not respond calls the run-command verb with select_window_1
// and send_to_workspace_2 while a TUI is attached: both are refused, and
// nothing changed.
//
// How this could pass wrongly, written down first:
//   - The command could fail for another reason (not run at all): the output
//     must name the refusal.
//   - The refusal could come after the daemon ran it: the daemon's focus and
//     the pane's workspace are read after.
func TestDaemonActionFromAPaneKeepsItsGrants(t *testing.T) {
	const sess = "da-t6"
	base := t.TempDir()
	writeConfig(t, base, "\n")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "reader", "--grants", "admin"); err != nil {
		t.Fatalf("new-window reader: %v: %s", err, out)
	}
	reader := windowIDByName(t, base, sess, "reader")
	term := attachIn(t, base, sess, startOpts{})
	waitWindowCount(t, term, 2, "both panes")
	if out, err := tuiosCLI(t, base, "focus-window", "-s", sess, reader); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	for i, action := range []string{"select_window_1", "send_to_workspace_2"} {
		outFile, done := filepath.Join(base, fmt.Sprint("t6-", i)), filepath.Join(base, fmt.Sprint("t6-", i, ".done"))
		line := fmt.Sprintf("%s call run-command '{\"session\":\"%s\",\"command\":\"%s\"}' > %s 2>&1; echo done > %s\n", tuiosBin, sess, action, outFile, done)
		if out, err := tuiosCLI(t, base, "send-text", "-s", sess, "-w", reader, line); err != nil {
			t.Fatalf("send-text: %v: %s", err, out)
		}
		deadline := time.Now().Add(shellTimeout)
		for {
			if _, err := os.Stat(done); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("run-command %s in the pane never finished", action)
			}
			pause(t, "poll again", 150*time.Millisecond)
		}
		got, _ := os.ReadFile(outFile)
		t.Logf("%s from the pane: %s", action, got)
		if !strings.Contains(string(got), "refused for this pane") {
			t.Fatalf("run-command %s from a pane without respond was not refused:\n%s", action, got)
		}
		s := daRead(t, base, sess)
		ws, _ := s.win(reader)
		if s.Focused != reader || ws != 1 {
			t.Fatalf("after the refused %s: focused %s, reader on workspace %d; want the reader focused on 1", action, s.Focused, ws)
		}
	}
	alive(t, term, "after the refused actions")
}

const daKeys = "[keybindings.window_management]\nsend_to_workspace_2 = [\"alt+x\"]\nresize_pane_right_5 = [\"alt+r\"]\nadd_master = [\"alt+a\"]\nremove_master = [\"alt+d\"]\nscroll_consume = [\"alt+c\"]\nresize_width_30 = [\"alt+w\"]\nset_tiling_scheme_alternate = [\"alt+t\"]\nmark_pane = [\"alt+o\"]\njoin_marked_down = [\"alt+u\"]\n"

func daSession(t *testing.T, name string, n int) (string, *tuitest.Terminal, *tuitest.Terminal) {
	t.Helper()
	base := t.TempDir()
	writeConfig(t, base, daKeys)
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}
	a := attachIn(t, base, name, startOpts{cols: bigCols, rows: bigRows})
	for i := 1; i < n; i++ {
		newWindow(t, a)
	}
	waitWindowCount(t, a, n, "the panes on the first client")
	enableTiling(t, a)
	b := attachIn(t, base, name, startOpts{cols: bigCols, rows: bigRows})
	waitForSettledGeometryIn(t, base, name, n)
	return base, a, b
}

func daWait(t *testing.T, base, sess, what string, ok func(daState) bool) daState {
	t.Helper()
	deadline := time.Now().Add(uiTimeout)
	for {
		s := daRead(t, base, sess)
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not hold: current %d focused %s %+v", what, s.Current, s.Focused, s.Windows)
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
}

func requireTiledToTheEdges(t *testing.T, term *tuitest.Terminal, what string) {
	t.Helper()
	waitUntil(t, what+": the tiled panes reach both sides of the screen on every row", 5*time.Second, func() (bool, string) {
		s := term.Screen()
		cols, rows := s.Size()
		for r := range max(0, rows-3) {
			for _, c := range []int{0, cols - 1} {
				if ru := s.Cell(c, r).Rune; ru < 0x2500 || ru > 0x257f {
					return false, fmt.Sprintf("row %d column %d has no pane border\n%s", r, c, term.Snapshot())
				}
			}
		}
		return true, ""
	})
}

func (s daState) minimized() int {
	n := 0
	for _, w := range s.Windows {
		if w.Minimized {
			n++
		}
	}
	return n
}

// TestDaemonActionFromAKeyReachesThePeer (T2): a batch A key pressed on one
// client changes the daemon's state, the other client draws the same, and a
// push from the other client does not undo it.
//
// How this could pass wrongly, written down first:
//   - Both screens could match with the change on neither: each step reads
//     the daemon's state for the value it set.
//   - The peer's later push could undo it after the check: requireOneLayout
//     makes both clients push, and the state is read again after.
//   - Both clients could keep the minimized pane's slot as a blank gap and
//     still draw the same screen: each client's panes must reach both sides
//     of the screen on every row.
func TestDaemonActionFromAKeyReachesThePeer(t *testing.T) {
	const name = "da-t2"
	base, a, b := daSession(t, name, 3)
	start := daRead(t, base, name)
	moved := start.Focused

	if err := a.SendKeys("m"); err != nil {
		t.Fatal(err)
	}
	daWait(t, base, name, "minimize_window from the first client", func(s daState) bool { return s.minimized() == 1 })
	requireTiledToTheEdges(t, a, "the first client after minimize_window")
	requireTiledToTheEdges(t, b, "the second client after minimize_window")
	requireSameScreens(t, a, b, "after minimize_window")
	if err := a.SendKeys("M"); err != nil {
		t.Fatal(err)
	}
	daWait(t, base, name, "restore_all from the first client", func(s daState) bool { return s.minimized() == 0 })
	requireOneLayout(t, base, name, a, b, 3, "after restore_all")
	if s := daRead(t, base, name); s.minimized() != 0 {
		t.Fatalf("a push brought a minimized pane back: %+v", s.Windows)
	}

	if out, err := tuiosCLI(t, base, "focus-window", "-s", name, moved); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, name, "the focus on the pane to move", func(s daState) bool { return s.Focused == moved })
	if err := a.SendKeys(tuitest.Alt("x")); err != nil {
		t.Fatal(err)
	}
	daWait(t, base, name, "send_to_workspace_2 from the first client", func(s daState) bool {
		ws, _ := s.win(moved)
		return ws == 2 && s.Current == 1
	})
	waitWindowCount(t, b, 2, "the second client after send_to_workspace_2")
	requireOneLayout(t, base, name, a, b, 3, "after send_to_workspace_2")
	if ws, _ := daRead(t, base, name).win(moved); ws != 2 {
		t.Fatalf("a push put the moved pane back on workspace %d", ws)
	}
	alive(t, a, "after the keys")
	alive(t, b, "after the keys")
}

// TestDaemonActionsFromTwoClientsAtOnce (T3): both clients press
// minimize_window at the same moment, then one of them presses restore_all,
// the first on even rounds and the second on odd ones, for ten rounds. The
// daemon runs each press in turn on the pane focused then, so every round
// minimizes two panes and restores them; both clients draw one layout.
//
// One client restores per round because a second restore_all changes nothing
// the test can wait for: under load it could reach the daemon after the next
// round's minimize from the other client, and restore that pane. The daemon
// keeps the order of one client's actions, not an order between two clients.
//
// How this could pass wrongly, written down first:
//   - The two presses could land one after the other by chance and both
//     count even on a path that loses one: ten rounds, each sent from two
//     goroutines at once, and every one must minimize two.
//   - A press could be lost and a later one make the count up: the count is
//     checked after every round, not only at the end.
//   - Both clients could keep a minimized pane's slot as a blank gap and
//     still draw the same screen: each client's panes must reach both sides
//     of the screen on every row.
func TestDaemonActionsFromTwoClientsAtOnce(t *testing.T) {
	const name = "da-t3"
	base, a, b := daSession(t, name, 4)
	var log strings.Builder
	for round := range 10 {
		together(t, a, "m", b, "m")
		s := daWait(t, base, name, fmt.Sprintf("round %d: two presses of minimize_window", round), func(s daState) bool { return s.minimized() >= 2 })
		pause(t, "the state must stay as it is", 300*time.Millisecond)
		if s = daRead(t, base, name); s.minimized() != 2 {
			t.Fatalf("round %d: %d panes minimized after two presses at once, want 2: %+v", round, s.minimized(), s.Windows)
		}
		requireTiledToTheEdges(t, a, fmt.Sprintf("round %d minimized, the first client", round))
		requireTiledToTheEdges(t, b, fmt.Sprintf("round %d minimized, the second client", round))
		requireSameScreens(t, a, b, fmt.Sprintf("round %d minimized", round))
		restorer := a
		if round%2 == 1 {
			restorer = b
		}
		if err := restorer.SendKeys("M"); err != nil {
			t.Fatal(err)
		}
		daWait(t, base, name, fmt.Sprintf("round %d: restore_all", round), func(s daState) bool { return s.minimized() == 0 })
		requireSameScreens(t, a, b, fmt.Sprintf("round %d restored", round))
		fmt.Fprintf(&log, "round %d: two minimized, all restored\n", round)
	}
	requireOneLayout(t, base, name, a, b, 4, "after every round")
	if err := os.WriteFile(filepath.Join(artifactDir(t), "daemon-actions-t3.txt"), []byte(log.String()), 0o600); err != nil {
		t.Logf("write the transcript: %v", err)
	}
}

func daGeom(t *testing.T, base, sess string, n int) map[string]winRect {
	t.Helper()
	m := map[string]winRect{}
	for _, r := range waitForSettledGeometryIn(t, base, sess, n) {
		m[r.ID] = r
	}
	return m
}

// TestDaemonDirectionActionsRunWithATUIAttached (T1, batch B): with a TUI on
// a tiled BSP session of two panes side by side, run-command runs
// terminal_focus_right, swap_left and resize_pane_right_5 in the daemon (routed
// false), each changing the daemon's state by its step, and the TUI draws
// the same layout.
//
// How this could pass wrongly, written down first:
//   - The TUI could run it and push: routed false is the daemon's answer.
//   - A step could hold already: the focus move starts on the left pane, swap
//     needs the pane order to change, resize needs the width to grow.
func TestDaemonDirectionActionsRunWithATUIAttached(t *testing.T) {
	const name = "da-b1"
	base, a, b := daSession(t, name, 2)
	g := daGeom(t, base, name, 2)
	var left, right string
	for id, r := range g {
		if left == "" || r.X < g[left].X {
			left = id
		}
	}
	for id := range g {
		if id != left {
			right = id
		}
	}
	if out, err := tuiosCLI(t, base, "focus-window", "-s", name, left); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, name, "the focus on the left pane", func(s daState) bool { return s.Focused == left })
	run := func(action string) {
		t.Helper()
		if daRun(t, base, name, action) {
			t.Fatalf("%s: run-command answered routed true; the TUI ran it, not the daemon", action)
		}
	}
	run("terminal_focus_right")
	daWait(t, base, name, "terminal_focus_right", func(s daState) bool { return s.Focused == right })
	run("swap_left")
	deadline := time.Now().Add(uiTimeout)
	for g = daGeom(t, base, name, 2); g[right].X >= g[left].X; g = daGeom(t, base, name, 2) {
		if time.Now().After(deadline) {
			t.Fatalf("swap_left: the right pane did not move left: %v", g)
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	w0 := g[right].Width
	run("resize_pane_right_5")
	deadline = time.Now().Add(uiTimeout)
	for g = daGeom(t, base, name, 2); g[right].Width < w0+4; g = daGeom(t, base, name, 2) {
		if time.Now().After(deadline) {
			t.Fatalf("resize_pane_right_5: the focused pane is %d wide, was %d", g[right].Width, w0)
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	requireOneLayout(t, base, name, a, b, 2, "after the direction actions")

	if out, err := tuiosCLI(t, base, "call", "arrange", `{"session":"`+name+`","op":"mode","mode":"scrolling"}`); err != nil {
		t.Fatalf("arrange mode scrolling: %v: %s", err, out)
	}
	if !daRun(t, base, name, "swap_left") {
		t.Fatalf("swap_left in the scrolling layout answered routed false; the daemon has no columns to swap")
	}
}

func daRootRatio(t *testing.T, base, sess string) float64 {
	t.Helper()
	out, err := tuiosCLI(t, base, "call", "layout-tree", `{"session":"`+sess+`"}`)
	if err != nil {
		t.Fatalf("layout-tree: %v\n%s", err, out)
	}
	var lt struct {
		Tree struct {
			Root struct {
				Ratio float64 `json:"split_ratio"`
			} `json:"root"`
		} `json:"tree"`
	}
	if err := json.Unmarshal([]byte(out), &lt); err != nil {
		t.Fatalf("read layout-tree: %v\n%s", err, out)
	}
	return lt.Tree.Root.Ratio
}

// TestDaemonResizeFromTwoClientsAtOnce (T3, batch B): both clients press
// resize_pane_right_5 at the same moment on the left pane of two, for three
// rounds. Every press must land in the session's tree, which every client
// lays out from: the root split moves by two steps of 5 cells in 120 a
// round, and the two clients draw one layout.
//
// The tree is read, not list-windows: with a client attached the daemon's
// rectangles are the ones a client last pushed, which can lag the tree until
// the next push. requireOneLayout at the end has both clients push and
// checks the rectangles agree.
//
// How this could pass wrongly, written down first:
//   - The presses could land one after the other by chance: each round sends
//     both at once, and the ratio is checked after every round.
//   - The pane could reach the layout's limit and stop for that reason: three
//     rounds of ten cells stay inside the 120 columns.
func TestDaemonResizeFromTwoClientsAtOnce(t *testing.T) {
	const name = "da-b3"
	base, a, b := daSession(t, name, 2)
	g := daGeom(t, base, name, 2)
	left := ""
	for id, r := range g {
		if left == "" || r.X < g[left].X {
			left = id
		}
	}
	if out, err := tuiosCLI(t, base, "focus-window", "-s", name, left); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, name, "the focus on the left pane", func(s daState) bool { return s.Focused == left })
	var log strings.Builder
	const step = 5.0 / bigCols
	ratio := daRootRatio(t, base, name)
	for round := range 3 {
		together(t, a, string(tuitest.Alt("r")), b, string(tuitest.Alt("r")))
		want := ratio + 2*step
		deadline := time.Now().Add(uiTimeout)
		now := daRootRatio(t, base, name)
		for now < want-step/2 && time.Now().Before(deadline) {
			pause(t, "poll again", 100*time.Millisecond)
			now = daRootRatio(t, base, name)
		}
		pause(t, "the state must stay as it is", 300*time.Millisecond)
		now = daRootRatio(t, base, name)
		fmt.Fprintf(&log, "round %d: root ratio %.4f -> %.4f (want %.4f)\n", round, ratio, now, want)
		if now < want-step/2 || now > want+step/2 {
			t.Fatalf("round %d: two presses of resize_pane_right_5 moved the root ratio from %.4f to %.4f, want %.4f: a press was lost\n%s", round, ratio, now, want, log.String())
		}
		requireSameScreens(t, a, b, fmt.Sprintf("round %d", round))
		ratio = now
	}
	requireOneLayout(t, base, name, a, b, 2, "after every round")
	if err := os.WriteFile(filepath.Join(artifactDir(t), "daemon-actions-b3.txt"), []byte(log.String()), 0o600); err != nil {
		t.Logf("write the transcript: %v", err)
	}
}

type daLayout struct {
	Mode   string `json:"mode"`
	Tiling bool   `json:"tiling"`
	Master struct {
		Count    int     `json:"count"`
		Position string  `json:"position"`
		Ratio    float64 `json:"ratio"`
	} `json:"master"`
	Tree json.RawMessage `json:"tree"`
}

func daReadLayout(t *testing.T, base, sess string) daLayout {
	t.Helper()
	out, err := tuiosCLI(t, base, "call", "layout-tree", `{"session":"`+sess+`"}`)
	if err != nil {
		t.Fatalf("layout-tree: %v\n%s", err, out)
	}
	var l daLayout
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("read layout-tree: %v\n%s", err, out)
	}
	return l
}

// TestDaemonLayoutActionsRunWithATUIAttached (T1, batch C1): with a TUI on
// a tiled session of four panes, run-command runs the layout shape actions
// in the daemon (routed false), each changing layout-tree by its step, and
// the TUI keeps drawing. The transcript goes to daemon-actions-c1.txt.
//
// How this could pass wrongly, written down first:
//   - The TUI could run each and push: routed false is the daemon's answer.
//   - A step could already hold: each check names a value the step before
//     did not have (a new mode, count, position, tree or tiling flag).
func TestDaemonLayoutActionsRunWithATUIAttached(t *testing.T) {
	const name = "da-c1"
	base, a, b := daSession(t, name, 4)
	var log strings.Builder
	step := func(action, what string, ok func(before, now daLayout) bool) {
		t.Helper()
		before := daReadLayout(t, base, name)
		if daRun(t, base, name, action) {
			t.Fatalf("%s: run-command answered routed true; the TUI ran it, not the daemon", action)
		}
		deadline := time.Now().Add(uiTimeout)
		for {
			now := daReadLayout(t, base, name)
			if ok(before, now) {
				fmt.Fprintf(&log, "%s: routed false, %s: mode %s tiling %v masters %d at %s\n", action, what, now.Mode, now.Tiling, now.Master.Count, now.Master.Position)
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %s did not hold: before %+v now %+v", action, what, before, now)
			}
			pause(t, "poll again", 100*time.Millisecond)
		}
	}
	step("rotate_split", "the tree changed", func(b, n daLayout) bool { return string(n.Tree) != string(b.Tree) })
	step("equalize_splits", "the tree is even", func(_, n daLayout) bool {
		return !strings.Contains(string(n.Tree), `"split_ratio":0.`) || strings.Count(string(n.Tree), `"split_ratio":0.5,`) >= 3
	})
	step("cycle_layout", "the layout is master-stack", func(_, n daLayout) bool { return n.Mode == "master-stack" })
	step("add_master", "one master more", func(b, n daLayout) bool { return n.Master.Count == max(b.Master.Count, 1)+1 })
	step("remove_master", "one master fewer", func(b, n daLayout) bool { return n.Master.Count == b.Master.Count-1 })
	step("cycle_master_position", "the masters moved", func(b, n daLayout) bool { return n.Master.Position != b.Master.Position })
	step("set_master_position_top", "the masters are on top", func(_, n daLayout) bool { return n.Master.Position == "top" })
	step("toggle_tiling", "tiling is off", func(_, n daLayout) bool { return !n.Tiling })
	step("toggle_tiling", "tiling is on again", func(_, n daLayout) bool { return n.Tiling })
	requireSameScreens(t, a, b, "after the layout actions")
	if err := os.WriteFile(filepath.Join(artifactDir(t), "daemon-actions-c1.txt"), []byte(log.String()), 0o600); err != nil {
		t.Logf("write the transcript: %v", err)
	}
	alive(t, a, "after the layout actions")
}

// TestDaemonMastersFromTwoClientsAtOnce (T3, batch C1): in master-stack on
// six panes, both clients press add_master at the same moment, then
// remove_master, for five rounds. Every press must land: the count goes up
// by two and back down by two each round, and the two clients draw one
// layout.
//
// How this could pass wrongly, written down first:
//   - The presses could land one after the other by chance: each is sent
//     from two goroutines at once, and the count is read after each.
//   - The count could reach its limit and stop for that reason: it moves
//     between 1 and 3 of six panes.
func TestDaemonMastersFromTwoClientsAtOnce(t *testing.T) {
	const name = "da-c3"
	base, a, b := daSession(t, name, 6)
	if out, err := tuiosCLI(t, base, "call", "arrange", `{"session":"`+name+`","op":"mode","mode":"master-stack"}`); err != nil {
		t.Fatalf("arrange mode master-stack: %v: %s", err, out)
	}
	count := func() int { return max(daReadLayout(t, base, name).Master.Count, 1) }
	waitCount := func(what string, want int) {
		t.Helper()
		deadline := time.Now().Add(uiTimeout)
		for count() != want && time.Now().Before(deadline) {
			pause(t, "poll again", 100*time.Millisecond)
		}
		pause(t, "the state must stay as it is", 300*time.Millisecond)
		if got := count(); got != want {
			t.Fatalf("%s: %d masters, want %d: a press was lost", what, got, want)
		}
	}
	var log strings.Builder
	n := count()
	for round := range 5 {
		together(t, a, string(tuitest.Alt("a")), b, string(tuitest.Alt("a")))
		waitCount(fmt.Sprintf("round %d, two add_master at once", round), n+2)
		requireSameScreens(t, a, b, fmt.Sprintf("round %d added", round))
		together(t, a, string(tuitest.Alt("d")), b, string(tuitest.Alt("d")))
		waitCount(fmt.Sprintf("round %d, two remove_master at once", round), n)
		requireSameScreens(t, a, b, fmt.Sprintf("round %d removed", round))
		fmt.Fprintf(&log, "round %d: %d -> %d -> %d masters\n", round, n, n+2, n)
	}
	if err := os.WriteFile(filepath.Join(artifactDir(t), "daemon-actions-c3.txt"), []byte(log.String()), 0o600); err != nil {
		t.Logf("write the transcript: %v", err)
	}
}

type daStrip struct {
	Scroll struct {
		Width   int `json:"column_width"`
		Columns []struct {
			Windows    []string `json:"windows"`
			Proportion float64  `json:"proportion"`
			FixedWidth int      `json:"fixed_width"`
		} `json:"columns"`
	} `json:"scroll"`
}

func daReadStrip(t *testing.T, base, sess string) (daStrip, string) {
	t.Helper()
	out, err := tuiosCLI(t, base, "call", "layout-tree", `{"session":"`+sess+`"}`)
	if err != nil {
		t.Fatalf("layout-tree: %v\n%s", err, out)
	}
	var st daStrip
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("read layout-tree: %v\n%s", err, out)
	}
	cols, _ := json.Marshal(st.Scroll.Columns)
	return st, string(cols)
}

// TestDaemonHeightStepRunsWithATUIAttached (T1, batch C2): in the split
// layout with a TUI attached, run-command runs resize_height_grow in the
// daemon (routed false) and the tree changes. The strip actions are
// multiclient_strip_ops_test.go's.
//
// How this could pass wrongly, written down first:
//   - The TUI could run it and push: routed false is the daemon's answer.
//   - The tree could hold already: it is compared before and after.
func TestDaemonHeightStepRunsWithATUIAttached(t *testing.T) {
	const name = "da-c2"
	base, a, _ := daSession(t, name, 4)
	before := daReadLayout(t, base, name).Tree
	if daRun(t, base, name, "resize_height_grow") {
		t.Fatalf("resize_height_grow: run-command answered routed true in the split layout")
	}
	deadline := time.Now().Add(uiTimeout)
	for string(daReadLayout(t, base, name).Tree) == string(before) {
		if time.Now().After(deadline) {
			t.Fatalf("resize_height_grow: the tree did not change")
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	alive(t, a, "after the height step")
}

func daFocusFirstColumn(t *testing.T, base, sess string) {
	t.Helper()
	st, sj := daReadStrip(t, base, sess)
	if len(st.Scroll.Columns) == 0 || len(st.Scroll.Columns[0].Windows) == 0 {
		t.Fatalf("no strip to focus: %s", sj)
	}
	id := st.Scroll.Columns[0].Windows[0]
	if out, err := tuiosCLI(t, base, "focus-window", "-s", sess, id); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, sess, "the focus on the first column", func(s daState) bool { return s.Focused == id })
}

// TestDaemonKillSessionAction (batch D): kill_session by run-command. With
// no client the daemon runs it as the kill-session verb (routed false) and
// the session is gone. With a TUI attached it stays routed: the action is
// the TUI's close dialog, which asks the person first, and the daemon does
// not take that question away. The session must still be there until the
// person answers, and gone after they confirm.
//
// How this could pass wrongly, written down first:
//   - The headless kill could fail and the session still look gone if the
//     listing were wrong: the other session of the same daemon must remain.
//   - The attached case could kill at once: the session is read after the
//     command and must still exist with the dialog on screen.
func TestDaemonKillSessionAction(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "\n")
	killDaemon(t, base)
	for _, n := range []string{"da-d1", "da-d2", "keep"} {
		if out, err := tuiosCLI(t, base, "new", n, "--detach"); err != nil {
			t.Fatalf("new %s: %v: %s", n, err, out)
		}
	}
	sessions := func() string {
		out, _ := tuiosCLI(t, base, "ls")
		return out
	}
	if daRun(t, base, "da-d1", "kill_session") {
		t.Fatalf("kill_session with no client answered routed true")
	}
	deadline := time.Now().Add(uiTimeout)
	for strings.Contains(sessions(), "da-d1") {
		if time.Now().After(deadline) {
			t.Fatalf("kill_session with no client left the session: %s", sessions())
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	if !strings.Contains(sessions(), "keep") {
		t.Fatalf("kill_session took another session too: %s", sessions())
	}

	term := attachIn(t, base, "da-d2", startOpts{})
	if !daRun(t, base, "da-d2", "kill_session") {
		t.Fatalf("kill_session with a TUI attached answered routed false; the person's dialog was skipped")
	}
	pause(t, "the state must stay as it is", 500*time.Millisecond)
	if !strings.Contains(sessions(), "da-d2") {
		t.Fatalf("kill_session with a TUI attached killed the session before the person answered: %s", sessions())
	}
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	alive(t, term, "after the person cancelled")
	if !strings.Contains(sessions(), "da-d2") {
		t.Fatalf("the session went after the person cancelled: %s", sessions())
	}
}

// TestDaemonPaneSizeActionsRunWithATUIAttached: with a TUI on a tiled BSP
// session of two panes side by side, run-command runs resize_width_70 in the
// daemon (routed false), and the TUI's keys for resize_width_30 and
// set_tiling_scheme_alternate go to the daemon as intents. Both clients draw
// the same layout after each.
//
// How this could pass wrongly, written down first:
//   - The TUI could run run-command's action and push: routed false is the
//     daemon's answer.
//   - A width could hold already: the pane starts at half, goes to 70, then
//     to 30.
//   - The scheme key could change the TUI's own tree and nothing else, and
//     the screen look the same: the check reads the scheme from the daemon's
//     tree with layout-tree.
//   - The TUI could run both keys itself and push the result, which looks
//     the same from outside: the daemon log must name each action as an
//     execute command the daemon received.
func TestDaemonPaneSizeActionsRunWithATUIAttached(t *testing.T) {
	const name = "da-size"
	base, a, b := daSession(t, name, 2)
	g := daGeom(t, base, name, 2)
	var left, right string
	for id, r := range g {
		if left == "" || r.X < g[left].X {
			left = id
		}
	}
	for id := range g {
		if id != left {
			right = id
		}
	}
	row := g[right].X + g[right].Width - g[left].X
	if out, err := tuiosCLI(t, base, "focus-window", "-s", name, left); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, name, "the focus on the left pane", func(s daState) bool { return s.Focused == left })
	waitWidth := func(what string, pct int) {
		t.Helper()
		want := row * pct / 100
		deadline := time.Now().Add(uiTimeout)
		for g = daGeom(t, base, name, 2); g[left].Width < want-2 || g[left].Width > want+2; g = daGeom(t, base, name, 2) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the left pane is %d wide, want about %d of %d", what, g[left].Width, want, row)
			}
			pause(t, "poll again", 100*time.Millisecond)
		}
	}
	if daRun(t, base, name, "resize_width_70") {
		t.Fatalf("resize_width_70: run-command answered routed true; the TUI ran it, not the daemon")
	}
	waitWidth("resize_width_70", 70)
	requireOneLayout(t, base, name, a, b, 2, "after resize_width_70")
	if err := a.SendKeys(tuitest.Alt("w")); err != nil {
		t.Fatal(err)
	}
	waitWidth("resize_width_30 from the first client", 30)
	requireOneLayout(t, base, name, a, b, 2, "after resize_width_30")

	scheme := func() int {
		t.Helper()
		out, err := tuiosCLI(t, base, "call", "layout-tree", `{"session":"`+name+`"}`)
		if err != nil {
			t.Fatalf("layout-tree: %v\n%s", err, out)
		}
		var lt struct {
			Tree struct {
				Scheme int `json:"auto_scheme"`
			} `json:"tree"`
		}
		if err := json.Unmarshal([]byte(out), &lt); err != nil {
			t.Fatalf("read layout-tree: %v\n%s", err, out)
		}
		return lt.Tree.Scheme
	}
	if s := scheme(); s == 1 {
		t.Fatalf("the tree's scheme is alternate before the key")
	}
	if err := a.SendKeys(tuitest.Alt("t")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(uiTimeout)
	for scheme() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("set_tiling_scheme_alternate from the first client: the daemon's tree has scheme %d, want 1", scheme())
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	daemonLog, _ := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
	for _, action := range []string{"resize_width_30", "set_tiling_scheme_alternate"} {
		if !strings.Contains(string(daemonLog), "args=["+action+"]") {
			t.Errorf("the key for %s did not reach the daemon as an action; the TUI ran it itself\n%s", action, daemonLogTail(base, 20))
		}
	}
	alive(t, a, "after the keys")
	alive(t, b, "after the keys")
}

// TestDaemonMarkAndJoinWithATUIAttached: with two TUI clients on a tiled
// session of two panes side by side, the first client's key for mark_pane
// marks the pane in the daemon's state, so the second client draws the mark
// too, and its key for join_marked_down moves the marked pane below the
// focused one through the daemon.
//
// How this could pass wrongly, written down first:
//   - The first client could mark the pane in its own state only, and draw
//     the badge: the check is list-windows and the second client's screen.
//   - The join could happen in the first client and be pushed: the daemon
//     log must name both keys as actions the daemon received.
//   - The panes could already be stacked: they start side by side, and the
//     marked one must end below the other.
func TestDaemonMarkAndJoinWithATUIAttached(t *testing.T) {
	const name = "da-mark"
	base, a, b := daSession(t, name, 2)
	g := daGeom(t, base, name, 2)
	var left, right string
	for id, r := range g {
		if left == "" || r.X < g[left].X {
			left = id
		}
	}
	for id := range g {
		if id != left {
			right = id
		}
	}
	if g[right].X <= g[left].X {
		t.Fatalf("the panes do not start side by side: %v", g)
	}
	r := &hpRig{t: t, base: base, sess: name}
	if out, err := tuiosCLI(t, base, "focus-window", "-s", name, left); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, name, "the focus on the left pane", func(s daState) bool { return s.Focused == left })
	if err := a.SendKeys(tuitest.Alt("o")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(uiTimeout)
	for !slices.Equal(r.read().marked(), []string{left}) {
		if time.Now().After(deadline) {
			t.Fatalf("mark_pane from the first client: list-windows marks %v, want [%s]", r.read().marked(), left)
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	if err := b.WaitForText("[marked]", uiTimeout); err != nil {
		t.Fatalf("the second client does not draw the mark: %v\n%s", err, b.Snapshot())
	}
	if out, err := tuiosCLI(t, base, "focus-window", "-s", name, right); err != nil {
		t.Fatalf("focus-window: %v: %s", err, out)
	}
	daWait(t, base, name, "the focus on the right pane", func(s daState) bool { return s.Focused == right })
	if err := a.SendKeys(tuitest.Alt("u")); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(uiTimeout)
	for g = daGeom(t, base, name, 2); g[left].Y <= g[right].Y || g[left].X != g[right].X; g = daGeom(t, base, name, 2) {
		if time.Now().After(deadline) {
			t.Fatalf("join_marked_down from the first client: the marked pane %v is not below %v", g[left], g[right])
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	if got := r.read().marked(); len(got) != 0 {
		t.Fatalf("after the join, list-windows still marks %v", got)
	}
	requireOneLayout(t, base, name, a, b, 2, "after join_marked_down")
	daemonLog, _ := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
	for _, action := range []string{"mark_pane", "join_marked_down"} {
		if !strings.Contains(string(daemonLog), "args=["+action+"]") {
			t.Errorf("the key for %s did not reach the daemon as an action; the TUI ran it itself\n%s", action, daemonLogTail(base, 20))
		}
	}
	alive(t, a, "after the keys")
	alive(t, b, "after the keys")
}

// TestDaemonFileActionsRunWithATUIAttached: with TUI clients attached,
// run-command file_create with a folder and a name runs in the daemon, not in
// a TUI, which would act on the row under its own cursor.
//
// How this could pass wrongly, written down first:
//   - The command could go to a TUI, which opens its create prompt and makes
//     nothing. The answer must say routed false, and the file must be on disk.
func TestDaemonFileActionsRunWithATUIAttached(t *testing.T) {
	const name = "da-files"
	base, a, b := daSession(t, name, 1)
	dir := filepath.Join(base, "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	params, _ := json.Marshal(map[string]any{"session": name, "command": "file_create", "args": []string{dir, "x.txt"}})
	out, err := tuiosCLI(t, base, "call", "run-command", string(params))
	if err != nil {
		t.Fatalf("run-command file_create: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"routed":false`) {
		t.Fatalf("run-command file_create went to a TUI: %s", out)
	}
	requireFile(t, filepath.Join(dir, "x.txt"), false, "file_create with a TUI attached")
	alive(t, a, "after file_create")
	alive(t, b, "after file_create")
}
