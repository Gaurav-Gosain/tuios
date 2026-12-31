package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

func railCycle(t *testing.T, term *tuitest.Terminal, base, from string, key tuitest.Key, want string) {
	t.Helper()
	if err := term.SendKeys(key); err != nil {
		t.Fatalf("press %v on %s: %v", key, from, err)
	}
	if got := attachedSession(base, from); got != want {
		t.Fatalf("the key on %s went to %s, want %s\n%s", from, got, want, term.Snapshot())
	}
}

func tuiosCLIIn(t *testing.T, base, dir string, args ...string) (string, error) {
	t.Helper()
	pinPreV080Looks(t, base)
	if out, done := simBeforeCLI(t, base, args); done {
		return out, nil
	}
	cmd := exec.Command(tuiosBin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func railLineWith(s tuitest.Screen, needle string) int {
	_, rows := s.Size()
	for r := range rows {
		if strings.Contains(s.Line(r), needle) {
			return r
		}
	}
	return -1
}

func railCellColumn(s tuitest.Screen, needle string) int {
	_, rows := s.Size()
	for r := range rows {
		line := s.Line(r)
		if c := strings.Index(line, needle); c >= 0 {
			return utf8.RuneCountInString(line[:c])
		}
	}
	return -1
}

// TestSidebarGroupsWorktrees drives the whole promise the way a person meets
// it: two worktree sessions of one repository appear under one row named after
// the repository, labelled by their branches, and a click on that row folds
// them away and says how many it is holding. The session cycle keys then skip
// the folded sessions and step out of the fold from one of them.
//
// The name is short on purpose. The harness roots XDG_RUNTIME_DIR at
// t.TempDir(), whose path carries the test's name, and the daemon's unix
// socket under it has 108 bytes to live in.
func TestSidebarGroupsWorktrees(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))

	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "plain", "--detach"); err != nil {
		t.Fatalf("create the plain session: %v: %s", err, out)
	}
	for _, branch := range []string{"feat/one", "feat/two"} {
		out, err := tuiosCLI(t, base, "worktree", "new", branch, "--repo", repo, "--detach")
		if err != nil {
			t.Fatalf("worktree new %s: %v: %s", branch, err, out)
		}
		if !strings.Contains(out, "Created session '") {
			t.Fatalf("worktree new %s did not report a session:\n%s", branch, out)
		}
	}
	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "solo", "--detach"); err != nil {
		t.Fatalf("create the solo session: %v: %s", err, out)
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "plain"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return countWindows(s) == 1
	}, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)

	toggleSidebarViaPalette(t, term)

	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "· repo") &&
			strings.Contains(text, "├─ feat/one") &&
			strings.Contains(text, "└─ feat/two")
	}, bootTimeout); err != nil {
		t.Fatalf("the rail never grouped the worktree sessions: %v\n%s", err, term.Snapshot())
	}

	screen := term.Screen()
	parent := railLineWith(screen, "· repo")
	first := railLineWith(screen, "├─ feat/one")
	if parent < 0 || first < 0 || parent >= first {
		t.Errorf("the repository row is on line %d and its first branch on %d, want the row above\n%s",
			parent, first, term.Snapshot())
	}
	if railLineWith(screen, "plain") < 0 {
		t.Errorf("the session that is not a worktree lost its row:\n%s", term.Snapshot())
	}
	saveFrame(t, term, "rail-worktrees")

	var wtPath string
	for _, r := range worktreeRows(t, base) {
		if r["session"] == "repo-feat-one" {
			wtPath, _ = r["path"].(string)
		}
	}
	if wtPath == "" {
		t.Fatalf("worktree ls has no path for repo-feat-one: %v", worktreeRows(t, base))
	}
	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "mine", "--detach"); err != nil {
		t.Fatalf("create the named session: %v: %s", err, out)
	}
	cd := "cd '" + wtPath + "' && printf '\\033]7;file://localhost%s\\007' \"$PWD\"\n"
	if err := paneSend(base, "mine", "0", cd); err != nil {
		t.Fatalf("move the named session into the worktree: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := railLineWith(s, "─ mine")
		return line >= 0 && strings.Contains(s.Line(line), "feat/one")
	}, 15*time.Second); err != nil {
		t.Fatalf("the named session in a worktree lost its name to the branch: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-worktree-named")

	if out, err := tuiosCLI(t, base, "set-session-name", "-s", "mine", "My label"); err != nil {
		t.Fatalf("set-session-name: %v: %s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railLineWith(s, "─ My label") >= 0
	}, 15*time.Second); err != nil {
		t.Fatalf("the display name never reached the worktree row: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-worktree-display-name")

	railCycle(t, term, base, "plain", tuitest.Alt('N'), "repo-feat-one")
	railCycle(t, term, base, "repo-feat-one", tuitest.Alt('P'), "plain")

	col, row := findOnScreen(t, term, "· repo")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		if strings.Contains(text, "feat/one") || strings.Contains(text, "feat/two") || strings.Contains(text, "My label") {
			return false
		}
		line := railLineWith(s, "repo")
		return line >= 0 && strings.Contains(s.Line(line), "3")
	}, uiTimeout); err != nil {
		t.Fatalf("the click did not fold the group into a row carrying its count: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "rail-worktrees-collapsed")

	railCycle(t, term, base, "plain", tuitest.Alt('N'), "solo")
	railCycle(t, term, base, "solo", tuitest.Alt('N'), "plain")
	railCycle(t, term, base, "plain", tuitest.Alt('P'), "solo")
	railCycle(t, term, base, "solo", tuitest.Alt('P'), "plain")
	for _, step := range []struct {
		from string
		key  tuitest.Key
		want string
	}{{"plain", tuitest.Alt('N'), "solo"}, {"solo", tuitest.Alt('P'), "plain"}} {
		if out, err := tuiosCLI(t, base, "switch-session", "-s", step.from, "repo-feat-two"); err != nil {
			t.Fatalf("switch-session repo-feat-two: %v\n%s", err, out)
		}
		if got := attachedSession(base, step.from); got != "repo-feat-two" {
			t.Fatalf("switch-session left the client on %s\n%s", got, term.Snapshot())
		}
		railCycle(t, term, base, "repo-feat-two", step.key, step.want)
	}
	saveFrame(t, term, "rail-worktrees-collapsed-cycle")

	alive(t, term, "after folding a worktree group")
}

// TestSidebarPillKeepsTreeBars attaches to a worktree session with the pill row
// style (#1399). The pill goes around the name only, so the tree bars of the
// group stay in one column and the names under them stay in another.
//
// Negative control: before the fix the pill wrapped the tree mark too, and its
// left cap pushed the current row's bar one column right.
func TestSidebarPillKeepsTreeBars(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))
	writeConfig(t, base, "[appearance.sidebar]\nenabled = true\nrow_style = \"pill\"\n")

	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "plain", "--detach"); err != nil {
		t.Fatalf("create the plain session: %v: %s", err, out)
	}
	for _, branch := range []string{"feat/one", "feat/two"} {
		if out, err := tuiosCLI(t, base, "worktree", "new", branch, "--repo", repo, "--detach"); err != nil {
			t.Fatalf("worktree new %s: %v: %s", branch, err, out)
		}
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "repo-feat-two"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "├─ feat/one") && strings.Contains(text, "feat/two")
	}, bootTimeout); err != nil {
		t.Fatalf("the rail never grouped the worktree sessions: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the rail never settled: %v", err)
	}
	screen := term.Screen()
	if branch, last := railCellColumn(screen, "├─"), railCellColumn(screen, "└─"); branch < 0 || branch != last {
		t.Errorf("the current row's bar is in column %d and its sibling's in column %d\n%s", last, branch, term.Snapshot())
	}
	if one, two := railCellColumn(screen, "feat/one"), railCellColumn(screen, "feat/two"); one < 0 || one != two {
		t.Errorf("the current row's name is in column %d and its sibling's in column %d\n%s", two, one, term.Snapshot())
	}
	railShot(t, term, "rail-pill-tree-bars")
}

// TestRailMainCheckoutIsRepoRow is the default layout of #1399, at the rail's
// normal width and at 18 columns: the main checkout's row is the repository's
// row, the worktree hangs off it, and the number beside each row is the key that
// opens it. A click on the name opens the session, and the fold mark folds the
// group by click, by keyboard and from the row's menu. A folded row shows what it
// holds, the attached session's mark included. The session cycle keys skip the
// folded worktree, keep the main checkout's row and step out of the fold from
// the worktree. An agent in the main checkout keeps its message in the Inbox.
//
// The worktree is made first, so the row order is not the creation order. The
// controls are in NEGATIVE_CONTROLS.md.
func TestRailMainCheckoutIsRepoRow(t *testing.T) {
	for _, width := range []int{30, 18} {
		t.Run(strconv.Itoa(width), func(t *testing.T) { railMainCheckoutIsRepoRow(t, width) })
	}
}

func railMainCheckoutIsRepoRow(t *testing.T, width int) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))
	writeConfig(t, base, `[appearance.sidebar]
enabled = true
show_numbers = true
width = `+strconv.Itoa(width)+`

[keybindings.window_management]
switch_session_2 = ["alt+shift+c"]
switch_session_3 = ["alt+shift+z"]
`)
	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "plain", "--detach"); err != nil {
		t.Fatalf("create the plain session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "worktree", "new", "f/one", "--repo", repo, "--detach"); err != nil {
		t.Fatalf("worktree new f/one: %v: %s", err, out)
	}
	if out, err := tuiosCLIIn(t, base, repo, "new", "mainsess", "--detach"); err != nil {
		t.Fatalf("create the main checkout's session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new-window", "AGENT", "-s", "mainsess", "--no-focus"); err != nil {
		t.Fatalf("open the agent's pane: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "set-agent-state", "done", "-s", "mainsess", "-w", "AGENT", "-m", "reached lunch"); err != nil {
		t.Fatalf("report the agent: %v: %s", err, out)
	}
	for _, win := range []string{"OTHERONE", "OTHERTWO"} {
		if out, err := tuiosCLI(t, base, "new-window", win, "-s", "plain", "--no-focus"); err != nil {
			t.Fatalf("open the pane %s: %v: %s", win, err, out)
		}
		if out, err := tuiosCLI(t, base, "set-agent-state", "idle", "-s", "plain", "-w", win, "-m", "another agent"); err != nil {
			t.Fatalf("report the agent %s: %v: %s", win, err, out)
		}
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "plain"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		head, child := railLineWith(s, "2 mainsess"), railLineWith(s, "3 └─ f/one")
		return head >= 0 && child == head+1
	}, bootTimeout); err != nil {
		t.Fatalf("the worktree never hung off the numbered main checkout row: %v\n%s", err, term.Snapshot())
	}
	if railLineWith(term.Screen(), "· repo") >= 0 {
		t.Errorf("the repository kept a row of its own\n%s", term.Snapshot())
	}
	windowManagementMode(t, term)

	if err := term.SendKeys(tuitest.Alt('C')); err != nil {
		t.Fatalf("send switch_session_2: %v", err)
	}
	if err := term.WaitForText("Session: mainsess", uiTimeout); err != nil {
		t.Fatalf("the key numbered 2 did not open the row numbered 2: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Alt('Z')); err != nil {
		t.Fatalf("send switch_session_3: %v", err)
	}
	if err := term.WaitForText("Session: repo-f-one", uiTimeout); err != nil {
		t.Fatalf("the key numbered 3 did not open the row numbered 3: %v\n%s", err, term.Snapshot())
	}
	railCycle(t, term, base, "repo-f-one", tuitest.Alt('P'), "mainsess")
	railCycle(t, term, base, "mainsess", tuitest.Alt('N'), "repo-f-one")

	foldMark := func(glyph string) (int, int) {
		return railCellColumn(term.Screen(), glyph), railLineWith(term.Screen(), glyph)
	}
	const focusMark = "▎"
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := railLineWith(s, "mainsess")
		return line >= 0 && !strings.Contains(s.Line(line), focusMark)
	}, uiTimeout); err != nil {
		t.Errorf("the open row wears the attached session's mark: %v\n%s", err, term.Snapshot())
	}
	col, row := foldMark("▾")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := railLineWith(s, "mainsess")
		return railLineWith(s, "f/one") < 0 && line >= 0 && strings.Contains(s.Line(line), focusMark)
	}, uiTimeout); err != nil {
		t.Fatalf("the folded row does not show the attached session: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-compact-folded-attached-"+strconv.Itoa(width))
	if !strings.Contains(term.Screen().Text(), "Session: repo-f-one") {
		t.Errorf("the fold mark changed the session\n%s", term.Snapshot())
	}

	railCycle(t, term, base, "repo-f-one", tuitest.Alt('P'), "mainsess")
	railCycle(t, term, base, "mainsess", tuitest.Alt('N'), "plain")
	railCycle(t, term, base, "plain", tuitest.Alt('P'), "mainsess")
	railCycle(t, term, base, "mainsess", tuitest.Alt('P'), "plain")
	railCycle(t, term, base, "plain", tuitest.Alt('Z'), "repo-f-one")
	railCycle(t, term, base, "repo-f-one", tuitest.Alt('N'), "plain")
	railShot(t, term, "rail-compact-folded-cycle-"+strconv.Itoa(width))

	col, row = foldMark("▸")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railLineWith(s, "f/one") >= 0 }, uiTimeout); err != nil {
		t.Fatalf("the fold mark did not open the group: %v\n%s", err, term.Snapshot())
	}

	col, row = railCellColumn(term.Screen(), "mainsess"), railLineWith(term.Screen(), "mainsess")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitForText("Session: mainsess", uiTimeout); err != nil {
		t.Fatalf("the row click did not open the main checkout's session: %v\n%s", err, term.Snapshot())
	}
	if railLineWith(term.Screen(), "f/one") < 0 {
		t.Errorf("opening the main checkout folded the group\n%s", term.Snapshot())
	}

	col, row = foldMark("▾")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := railLineWith(s, "mainsess")
		if railLineWith(s, "f/one") >= 0 || line < 0 || !strings.Contains(s.Line(line), "▸") {
			return false
		}
		return width < 30 || strings.Contains(s.Line(line), "+1")
	}, uiTimeout); err != nil {
		t.Fatalf("the fold mark did not fold the group: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-compact-folded-"+strconv.Itoa(width))
	col, row = foldMark("▸")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railLineWith(s, "f/one") >= 0
	}, uiTimeout); err != nil {
		t.Fatalf("the fold mark did not open the group: %v\n%s", err, term.Snapshot())
	}

	menu := func(pick string) {
		t.Helper()
		c, r := railCellColumn(term.Screen(), "mainsess"), railLineWith(term.Screen(), "mainsess")
		mouseClick(t, term, c, r, tuitest.MouseRight, 0)
		if err := term.WaitForText(pick, uiTimeout); err != nil {
			t.Fatalf("the row's menu has no %s: %v\n%s", pick, err, term.Snapshot())
		}
		railShot(t, term, "rail-compact-menu-"+strconv.Itoa(width))
		c, r = findOnScreen(t, term, pick)
		mouseClick(t, term, c, r, tuitest.MouseLeft, 0)
	}
	menu("Fold group")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := railLineWith(s, "mainsess")
		return !strings.Contains(s.Text(), "Fold group") && railLineWith(s, "f/one") < 0 &&
			line >= 0 && strings.Contains(s.Line(line), "▸")
	}, uiTimeout); err != nil {
		t.Fatalf("the menu's fold did not fold the group: %v\n%s", err, term.Snapshot())
	}
	menu("Unfold group")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railLineWith(s, "f/one") >= 0 }, uiTimeout); err != nil {
		t.Fatalf("the menu's unfold did not open the group: %v\n%s", err, term.Snapshot())
	}
	menu("New worktree...")
	if err := term.WaitForText("Branch", uiTimeout); err != nil {
		t.Fatalf("New worktree on the main checkout's row opened no dialog: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("close the dialog: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "Branch") }, uiTimeout); err != nil {
		t.Fatalf("the dialog did not close: %v\n%s", err, term.Snapshot())
	}

	windowManagementMode(t, term)
	if err := term.SendKeys("s"); err != nil {
		t.Fatalf("enter the rail: %v", err)
	}
	if err := term.WaitForText(railPill, uiTimeout); err != nil {
		t.Fatalf("s did not give the keyboard to the rail: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("k"); err != nil {
		t.Fatalf("move to the fold mark: %v", err)
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the rail never settled: %v", err)
	}
	railShot(t, term, "rail-compact-fold-cursor-"+strconv.Itoa(width))
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("activate the fold mark: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railLineWith(s, "f/one") < 0 && strings.Contains(s.Text(), railPill)
	}, uiTimeout); err != nil {
		t.Fatalf("enter on the fold mark did not fold the group and keep the rail: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("activate the fold mark again: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railLineWith(s, "f/one") >= 0 }, uiTimeout); err != nil {
		t.Fatalf("enter on the fold mark did not open the group: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("leave the rail: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), railPill) }, uiTimeout); err != nil {
		t.Fatalf("esc did not leave the rail: %v\n%s", err, term.Snapshot())
	}

	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatalf("open the Inbox: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		if !strings.Contains(s.Text(), "Search agents") {
			return false
		}
		_, rows := s.Size()
		for r := range rows {
			if line := s.Line(r); strings.Contains(line, "reached lunch") && !strings.Contains(line, "Says:") {
				return true
			}
		}
		return false
	}, uiTimeout); err != nil {
		t.Fatalf("the Inbox row lost the agent's message: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-compact-inbox-"+strconv.Itoa(width))
	alive(t, term, "after folding the main checkout's row")
}

// TestRailMainCheckoutSiblings is two sessions in one main checkout. Only a
// worktree hangs off the repository's row: the second session in the main
// checkout is not a worktree of the first, so it is a plain row at the same
// indent, with no tree mark, numbered in its place. Folding the group hides the
// worktree and leaves that row, and the count says one. With the worktree gone
// there is no group to fold, and both sessions are plain rows.
//
// The controls are in NEGATIVE_CONTROLS.md.
func TestRailMainCheckoutSiblings(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))
	writeConfig(t, base, "[appearance.sidebar]\nenabled = true\nshow_numbers = true\nwidth = 30\n")
	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "plain", "--detach"); err != nil {
		t.Fatalf("create the plain session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "worktree", "new", "f/one", "--repo", repo, "--detach"); err != nil {
		t.Fatalf("worktree new f/one: %v: %s", err, out)
	}
	for _, name := range []string{"mainsess", "mainsib"} {
		if out, err := tuiosCLIIn(t, base, repo, "new", name, "--detach"); err != nil {
			t.Fatalf("create the main checkout's session %s: %v: %s", name, err, out)
		}
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "plain"}})
	siblings := func(s tuitest.Screen) bool {
		sib := railLineWith(s, "mainsib")
		return sib >= 0 && strings.Contains(s.Line(sib), "4 mainsib") &&
			!strings.ContainsAny(s.Line(sib), "└├") &&
			railCellColumn(s, "mainsib") == railCellColumn(s, "mainsess")
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		head, child := railLineWith(s, "2 mainsess"), railLineWith(s, "3 └─ f/one")
		return head >= 0 && child == head+1 && siblings(s)
	}, bootTimeout); err != nil {
		t.Fatalf("the second session in the main checkout is not a plain row beside the repository's row: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-main-siblings-open")

	col, row := railCellColumn(term.Screen(), "▾"), railLineWith(term.Screen(), "▾")
	if row != railLineWith(term.Screen(), "mainsess") {
		t.Fatalf("the fold mark is not on the repository's row\n%s", term.Snapshot())
	}
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		head := railLineWith(s, "mainsess")
		return railLineWith(s, "f/one") < 0 && head >= 0 && strings.Contains(s.Line(head), "+1") &&
			railLineWith(s, "mainsib") >= 0
	}, uiTimeout); err != nil {
		t.Fatalf("the fold did not hide only the worktree, counted as +1: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-main-siblings-folded")

	if out, err := tuiosCLI(t, base, "kill-session", "repo-f-one"); err != nil {
		t.Fatalf("kill the worktree session: %v: %s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		head := railLineWith(s, "2 mainsess")
		return head >= 0 && railLineWith(s, "3 mainsib") == head+1 &&
			!strings.ContainsAny(s.Text(), "▾▸") && !strings.ContainsAny(s.Line(head+1), "└├")
	}, uiTimeout); err != nil {
		t.Fatalf("two sessions in a main checkout with no worktree are not two plain rows: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "rail-main-siblings-no-worktree")
	alive(t, term, "after the main checkout's sessions lost their worktree")
}

// TestSidebarGroupsMainCheckout drives the same grouping with the main
// checkout gathered in: with group_main on, the session whose directory is the
// repository itself sits under the repo row with the worktrees, a click on
// the header opens that session instead of folding, and the fold gesture
// lives on the header's right-click menu.
func TestSidebarGroupsMainCheckout(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))
	writeConfig(t, base, "[appearance.sidebar]\ngroup_main = true\n")

	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "plain", "--detach"); err != nil {
		t.Fatalf("create the plain session: %v: %s", err, out)
	}
	if out, err := tuiosCLIIn(t, base, repo, "new", "mainsess", "--detach"); err != nil {
		t.Fatalf("create the main checkout's session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "worktree", "new", "feat/one", "--repo", repo, "--detach"); err != nil {
		t.Fatalf("worktree new feat/one: %v: %s", err, out)
	}

	rows := worktreeRows(t, base)
	for session, wantMain := range map[string]bool{"mainsess": true, "repo-feat-one": false} {
		var row map[string]any
		for _, candidate := range rows {
			if candidate["session"] == session {
				row = candidate
				break
			}
		}
		if row == nil {
			t.Errorf("worktree ls has no row for %s: %v", session, rows)
			continue
		}
		if got, ok := row["main"].(bool); !ok || got != wantMain {
			t.Errorf("worktree ls --json main for %s = %v, want %t", session, row["main"], wantMain)
		}
	}

	out, err := tuiosCLI(t, base, "__complete", "worktree", "rm", "")
	if err != nil {
		t.Fatalf("complete worktree rm: %v: %s", err, out)
	}
	completions := make(map[string]bool)
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, ":") {
			break
		}
		completions[line] = true
	}
	if completions["mainsess"] {
		t.Errorf("worktree rm completion offers the main checkout: %s", out)
	}
	if !completions["repo-feat-one"] {
		t.Errorf("worktree rm completion omits the linked worktree: %s", out)
	}

	listed := herdrCall(t, base, "workspace.list", map[string]any{})
	for session, wantLinked := range map[string]bool{"mainsess": false, "repo-feat-one": true} {
		found := false
		for _, raw := range listed["workspaces"].([]any) {
			workspace := raw.(map[string]any)
			if workspace["label"] != session {
				continue
			}
			found = true
			worktree, ok := workspace["worktree"].(map[string]any)
			if !ok {
				t.Errorf("herdr workspace %s has no worktree record: %v", session, workspace)
				break
			}
			if got := worktree["is_linked_worktree"]; got != wantLinked {
				t.Errorf("herdr is_linked_worktree for %s = %v, want %t", session, got, wantLinked)
			}
		}
		if !found {
			t.Errorf("herdr workspace.list has no %s workspace: %v", session, listed)
		}
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "plain"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return countWindows(s) == 1
	}, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	toggleSidebarViaPalette(t, term)

	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railLineWith(s, "· repo") >= 0 &&
			railLineWith(s, "feat/one") >= 0 &&
			railLineWith(s, "─ main") >= 0
	}, bootTimeout); err != nil {
		t.Fatalf("the rail never grouped the main checkout with the worktrees: %v\n%s", err, term.Snapshot())
	}
	header := railLineWith(term.Screen(), "· repo")
	if main := railLineWith(term.Screen(), "─ main"); main <= header {
		t.Errorf("the main checkout's row is not under the repo header\n%s", term.Snapshot())
	}

	col, row := findOnScreen(t, term, "─ main")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitForText("Session: mainsess", uiTimeout); err != nil {
		t.Fatalf("a click on the main checkout's row did not open its session: %v\n%s", err, term.Snapshot())
	}
	col, row = findOnScreen(t, term, "· repo")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		if strings.Contains(text, "feat/one") || strings.Contains(text, "─ main") {
			return false
		}
		line := railLineWith(s, "repo")
		return line >= 0 && strings.Contains(s.Line(line), "2") && strings.Contains(s.Line(line), "▸") &&
			strings.Contains(s.Line(line), "▎")
	}, uiTimeout); err != nil {
		t.Fatalf("the header click did not fold the group into a row with its count and the attached session's mark: %v\n%s", err, term.Snapshot())
	}
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railLineWith(s, "feat/one") >= 0 }, uiTimeout); err != nil {
		t.Fatalf("the header click did not open the group: %v\n%s", err, term.Snapshot())
	}

	mouseClick(t, term, col, row, tuitest.MouseRight, 0)
	if err := term.WaitForText("Fold group", uiTimeout); err != nil {
		t.Fatalf("the header's menu offered no fold: %v\n%s", err, term.Snapshot())
	}
	col, row = findOnScreen(t, term, "Fold group")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		if strings.Contains(text, "feat/one") || strings.Contains(text, "─ main") {
			return false
		}
		line := railLineWith(s, "repo")
		return line >= 0 && strings.Contains(s.Line(line), "2")
	}, uiTimeout); err != nil {
		t.Fatalf("the menu's fold did not fold the group into a row carrying its count: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "rail-group-main")

	alive(t, term, "after grouping the main checkout")
}

// TestRailRevealsGroupedRow is #1386: a switch scrolls the sessions section to
// the attached session's own row, counted in the rows the section draws. The
// rows hold space and repository headings that the session list does not, so
// the list's index and length are the wrong numbers.
//
// The rail draws nine rows for six sessions: aa, top-a, bb, top-b, first, other,
// repo, feat/one, feat/two. The controls are in NEGATIVE_CONTROLS.md.
func TestRailRevealsGroupedRow(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	writeConfig(t, base, "[appearance.sidebar]\nenabled = true\nwidth = 28\nsections = \"sessions:50,terminals:50\"\n")
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))

	plain := t.TempDir()
	for _, args := range [][]string{
		{"new", "top-a", "--detach", "--space", "aa"},
		{"new", "top-b", "--detach", "--space", "bb"},
		{"new", "first", "--detach"},
		{"new", "other", "--detach"},
		{"worktree", "new", "feat/one", "--repo", repo, "--detach"},
		{"worktree", "new", "feat/two", "--repo", repo, "--detach"},
	} {
		if out, err := tuiosCLIIn(t, base, plain, args...); err != nil {
			t.Fatalf("tuios %v: %v: %s", args, err, out)
		}
	}

	term := startIn(t, base, startOpts{cols: 120, rows: 15, args: []string{"attach", "first"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)

	inSessions := func(s tuitest.Screen, needle string) bool {
		row := railRowOf(s, needle)
		return row >= 0 && row < railRowOf(s, "terminals")
	}
	clientShows(t, base, "first")
	current := "first"
	switchTo := func(session string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, "switch-session", "-s", current, session); err != nil {
			t.Fatalf("switch-session %s: %v: %s", session, err, out)
		}
		clientShows(t, base, session)
		current = session
	}
	shows := func(what, needle string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool { return inSessions(s, needle) }, uiTimeout); err != nil {
			railShot(t, term, "reveal-failed")
			t.Fatalf("%s: the sessions section does not show %s: %v\n%s", what, needle, err, term.Snapshot())
		}
	}

	if err := term.WaitFor(func(s tuitest.Screen) bool { return inSessions(s, "· repo") }, bootTimeout); err != nil {
		t.Fatalf("the rail never grouped the sessions: %v\n%s", err, term.Snapshot())
	}
	if inSessions(term.Screen(), "feat/two") {
		t.Fatalf("feat/two is already on the rail, so the rail is too tall to test a reveal\n%s", term.Snapshot())
	}
	railShot(t, term, "reveal-before")
	switchTo("repo-feat-two")
	shows("a switch to the last row", "feat/two")
	railShot(t, term, "reveal-last-row")

	if err := term.Resize(120, 12); err != nil {
		t.Fatalf("resize: %v", err)
	}
	switchTo("top-a")
	shows("a switch to the top", "top-a")
	switchTo("other")
	shows("a switch to the middle", "other")
	railShot(t, term, "reveal-middle-row")

	switchTo("repo-feat-two")
	shows("a switch back to the last row", "feat/two")
	col, row := findOnScreen(t, term, "· repo")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railRowOf(s, "feat/two") < 0 }, uiTimeout); err != nil {
		t.Fatalf("the click did not fold the repository: %v\n%s", err, term.Snapshot())
	}
	switchTo("top-a")
	shows("a switch away from the folded repository", "top-a")
	if inSessions(term.Screen(), "· repo") {
		t.Fatalf("the repository's row is still on screen, so the switch back tests nothing\n%s", term.Snapshot())
	}
	switchTo("repo-feat-two")
	shows("a switch into the folded repository", "· repo")
	if railRowOf(term.Screen(), "feat/two") >= 0 {
		t.Errorf("the switch opened the folded repository\n%s", term.Snapshot())
	}
	railShot(t, term, "reveal-folded")

	if out, err := tuiosCLIIn(t, base, plain, "switch-session", "-s", current, "--create", "--cwd", plain, "newest"); err != nil {
		t.Fatalf("switch-session --create: %v: %s", err, out)
	}
	clientShows(t, base, "newest")
	shows("a switch to a new session", "newest")
	current = "newest"
	railShot(t, term, "reveal-new-session")

	if out, err := tuiosCLIIn(t, base, repo, "new", "mainsess", "--detach"); err != nil {
		t.Fatalf("create the main checkout's session: %v: %s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railRowOf(s, "· repo") < 0 }, uiTimeout); err != nil {
		t.Fatalf("the repository kept a row of its own: %v\n%s", err, term.Snapshot())
	}
	switchTo("top-a")
	shows("a switch away from the main checkout's row", "top-a")
	if inSessions(term.Screen(), "mainsess") {
		t.Fatalf("the main checkout's row is still on screen, so the switch back tests nothing\n%s", term.Snapshot())
	}
	switchTo("repo-feat-two")
	shows("a switch into the fold on a main checkout's row", "mainsess")
	if railRowOf(term.Screen(), "feat/two") >= 0 {
		t.Errorf("the switch opened the folded repository\n%s", term.Snapshot())
	}
	railShot(t, term, "reveal-folded-main-row")
}

// TestWorktreeNewFromAPaneSwitchesTheClient holds tuios worktree new, run in a
// pane without --detach, to a switch of the client that shows the pane. An
// attach there would draw a second client inside the pane. Before the fix it
// did: the outer client stayed on plain and a nested one showed the new
// session, so two sessions counted as attached.
func TestWorktreeNewFromAPaneSwitchesTheClient(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))

	if out, err := tuiosCLIIn(t, base, t.TempDir(), "new", "plain", "--detach"); err != nil {
		t.Fatalf("create the plain session: %v: %s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "plain"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return countWindows(s) == 1
	}, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	waitShown(t, base, "plain", "the client attached")

	pane := focusedWindowOf(t, base, "plain")
	code := filepath.Join(t.TempDir(), "code")
	typeInPane(t, base, "plain", pane, tuiosBin+" worktree new feat/inpane --repo "+repo+"; echo $? >"+code)

	waitShown(t, base, "repo-feat-inpane", "worktree new from a pane")
	waitUntil(t, "worktree new to exit", uiTimeout, func() (bool, string) {
		b, err := os.ReadFile(code)
		return err == nil && strings.TrimSpace(string(b)) == "0", string(b)
	})
	alive(t, term, "after worktree new from a pane")
	saveFrame(t, term, "worktree-new-from-pane")
}
