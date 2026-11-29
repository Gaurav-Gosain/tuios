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

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// The review overlay, end to end through the binary a person runs: a fan of
// two fake agents in a throwaway repository, a client attached to one of
// them, and the keys a person presses. Nothing here touches any repository
// but the one fanFixture makes.

// reviewFan starts a fan of two fake agents named try/NAME, waits for both
// prompts to be typed, and changes README in the second attempt during its
// agent's turn. It returns the second attempt's session.
//
// The change has to land inside the turn. A turn's checkpoint is taken when
// it ends, and a line made after the last checkpoint is the agent's only
// while the agent works, the person's otherwise. The fake's turn lasts a
// second, so on a slow runner README was written after that checkpoint, the
// line was the person's, and the note went to the person. So the fake's turn
// is held open (fanTurnGate) from before the fan starts until README is
// written.
func reviewFan(t *testing.T, base, repo, name string) string {
	t.Helper()
	gate := fanTurnGate(base)
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(gate) }()
	second, path := reviewFanAt(t, base, repo, name)
	if out, err := tuiosCLI(t, base, "wait-for", "agent-state", "-s", second, "--until", "working", "--timeout", "30000"); err != nil {
		t.Fatalf("the second attempt's agent never started its turn: %v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(path, "README"), []byte("hello\nretry three times\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return second
}

// reviewFanAt starts the fan reviewFan does and returns the second attempt's
// session and its worktree, changing nothing in it.
func reviewFanAt(t *testing.T, base, repo, name string) (string, string) {
	t.Helper()
	if out, err := tuiosCLI(t, base, "new", "plain", "--detach"); err != nil {
		t.Fatalf("start the daemon: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "fan", "2", "--agent", "claude", "--repo", repo, "--name", "try/"+name, "Do the thing."); err != nil {
		t.Fatalf("fan: %v: %s", err, out)
	}
	second := "repo-try-" + name + "-2"
	var path string
	deadline := time.Now().Add(30 * time.Second)
	pace := newPollPace(500 * time.Millisecond)
	for {
		sent := 0
		for _, r := range worktreeRows(t, base, "--group", "try/"+name) {
			if r["prompt_status"] == "sent" {
				sent++
			}
			if r["session"] == second {
				path, _ = r["path"].(string)
			}
		}
		if sent == 2 && path != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the first prompts were never sent")
		}
		pace.wait()
	}
	return second, path
}

// sendKeys presses keys one after another, each in a write of its own. A
// lone esc waits insertGuard before the next key, so the next key is not
// read with it as alt and that key. No other key waits: tuios reads the keys
// in order, and a test that needs a key's effect waits for it on the screen.
func sendKeys(t *testing.T, term *tuitest.Terminal, keys ...any) {
	t.Helper()
	for _, k := range keys {
		if err := term.SendKeys(k); err != nil {
			t.Fatalf("press %q: %v", k, err)
		}
		if loneEsc(k) {
			time.Sleep(insertGuard)
		}
	}
}

// loneEsc reports whether k sends a bare esc, the one key whose meaning
// depends on what follows it.
func loneEsc(k any) bool {
	switch v := k.(type) {
	case tuitest.Key:
		return v == tuitest.Esc
	case string:
		return v == "\x1b"
	}
	return false
}

// waitScreen waits for every marker to be on screen.
func waitScreen(t *testing.T, term *tuitest.Terminal, what string, markers ...string) {
	t.Helper()
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		for _, m := range markers {
			if !strings.Contains(text, m) {
				return false
			}
		}
		return true
	}, uiTimeout); err != nil {
		t.Fatalf("%s: %v\n%s", what, err, term.Snapshot())
	}
}

// TestReviewOverlayNotesSendCompareAndKeep drives the whole review from the
// keyboard: ctrl+b v on an attempt's agent opens its diff against the fan's
// base, c and C leave a note on a line and one on the hunk, S sends both to
// the agent as one message from the person once it rests, and the queue is
// empty after. w shows both attempts; V runs a check that passes in one and
// fails in the other, and the rows say so; K and y keep one, and the other
// session is gone.
//
// Negative controls: with ReviewSend sending no human_nonce, the message
// says "from a script" and the wait for "from the person" times out; with
// reviewTickIfRunning scheduling no read, the rows stay "running"; with
// ReviewCompareConfirm ignoring y, the other session is still listed.
func TestReviewOverlayNotesSendCompareAndKeep(t *testing.T) {
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "ov")
	other := "repo-try-ov"

	term := attachIn(t, base, session, startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "1 file", "vs main", "M README", "retry three times", "c note")
	saveFrame(t, term, "review-overlay-120x40")

	// The cursor starts on the hunk; two rows down is the added line.
	sendKeys(t, term, "j", "j", "c")
	waitScreen(t, term, "c did not open the note line", "save", "drop")
	if err := term.SendKeys("say why three"); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, tuitest.Enter)
	waitScreen(t, term, "the note never showed under its line", "note: say why three", "1 note")
	sendKeys(t, term, "C")
	if err := term.SendKeys("add a test"); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, tuitest.Enter)
	waitScreen(t, term, "the hunk note never showed", "note (hunk): add a test", "S send 2 notes")
	saveFrame(t, term, "review-overlay-notes")

	sendKeys(t, term, "S")
	deadline := time.Now().Add(30 * time.Second)
	for {
		pane, _ := tuiosCLI(t, base, "capture-pane", "-s", session)
		if strings.Contains(pane, "Review notes on your changes (vs main), from the person:") &&
			strings.Contains(pane, "say why three") && strings.Contains(pane, "add a test") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the agent never received the notes as the person's:\n%s", pane)
		}
		time.Sleep(500 * time.Millisecond)
	}
	for {
		out, err := tuiosCLI(t, base, "queue", "ls", "-s", session)
		if err == nil && strings.Contains(out, "Nothing is queued") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the queue never emptied: %v\n%s", err, out)
		}
		time.Sleep(500 * time.Millisecond)
	}
	waitScreen(t, term, "the notes never read as sent", "sent ")

	// The compare view.
	sendKeys(t, term, "w")
	waitScreen(t, term, "the compare view never showed both attempts", "Compare  try/ov in repo, 2 attempts", other+" ", session, "not run")
	waitScreen(t, term, "the compare view never counted the change", "+1 -0")
	saveFrame(t, term, "review-compare-120x40")

	sendKeys(t, term, "V")
	waitScreen(t, term, "V did not open the command line", "Run in every attempt:")
	if err := term.SendKeys("grep -q three README"); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "grep -q three README passed") && strings.Contains(text, "grep -q three README failed, exit 1")
	}, shellTimeout); err != nil {
		t.Fatalf("the rows never said passed and failed: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "review-compare-verified")

	// The cursor is on the attempt the review came from, the one kept.
	sendKeys(t, term, "K")
	waitScreen(t, term, "K did not ask", "Keep "+session+" and remove "+other+"?")
	sendKeys(t, term, "y")
	waitScreen(t, term, "keep never answered", "Kept "+session+".")
	deadline = time.Now().Add(30 * time.Second)
	for {
		out, _ := tuiosCLI(t, base, "ls")
		if !strings.Contains(out, other+" ") && !strings.Contains(out, other+"\n") && strings.Contains(out, session) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the other attempt is still there:\n%s", out)
		}
		time.Sleep(500 * time.Millisecond)
	}
	sendKeys(t, term, tuitest.Esc, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "next hunk") && !strings.Contains(s.Text(), "esc back")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not close the review: %v\n%s", err, term.Snapshot())
	}
	alive(t, term, "after the review")
}

// TestReviewOverlayAt80x24 opens the review and the compare view on an
// 80x24 terminal: both fit, no row runs past the edge, and the compare
// view's check column uses its short words.
func TestReviewOverlayAt80x24(t *testing.T) {
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "sm")

	term := attachIn(t, base, session, startOpts{cols: 80, rows: 24})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "M README", "retry three times", "esc close")
	assertNoLineOverflow(t, term.Screen(), 80, "the review at 80x24")
	saveFrame(t, term, "review-overlay-80x24")

	sendKeys(t, term, "w")
	waitScreen(t, term, "the compare view never opened", "Compare", "repo-try-sm ", session, "esc back")
	assertNoLineOverflow(t, term.Screen(), 80, "the compare view at 80x24")
	saveFrame(t, term, "review-compare-80x24")
	sendKeys(t, term, tuitest.Esc, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "esc close")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not close the review: %v\n%s", err, term.Snapshot())
	}
}

// TestReviewFrameAndStatusLine is the review's frame and its status line on
// the real terminal. The rules under the header and above the footer meet the
// frame's sides; a dock message from anything else, here another client
// opening a window, stays off the review's status line and the compare
// view's; and a message the review raised itself is shown there. The frames
// are saved under artifactDir.
//
// How this could pass wrongly, written down first: the other client's window
// might not reach this client before the check ends, so the check waits for
// the window to be listed and then watches the screen for as long as the
// message lives; and the status line might show nothing at all, so the
// review's own message is asserted to show.
func TestReviewFrameAndStatusLine(t *testing.T) {
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "fr")
	dir := artifactDir(t)

	term := attachIn(t, base, session, startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "M README", "esc close")
	joined := 0
	for l := range strings.SplitSeq(term.Snapshot(), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "├") && strings.HasSuffix(l, "┤") {
			joined++
		}
		if strings.HasPrefix(l, "│─") {
			t.Errorf("a rule stops short of the frame: %q", l)
		}
	}
	if joined < 2 {
		t.Errorf("%d rules meet the frame, want the header's and the footer's\n%s", joined, term.Snapshot())
	}
	saveArtifact(t, term, dir, "review")

	if out, err := tuiosCLI(t, base, "new-window", "extra", "-s", session, "--no-focus"); err != nil {
		t.Fatalf("open a window from another client: %v\n%s", err, out)
	}
	watchAbsent := func(where string) {
		t.Helper()
		deadline := time.Now().Add(2500 * time.Millisecond)
		for time.Now().Before(deadline) {
			if text := term.Screen().Text(); strings.Contains(text, "Window created") {
				t.Fatalf("the %s shows a dock message it did not raise\n%s", where, term.Snapshot())
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	watchAbsent("review")

	sendKeys(t, term, "w")
	waitScreen(t, term, "the compare view never opened", "Compare", "esc back")
	if out, err := tuiosCLI(t, base, "new-window", "extra-2", "-s", session, "--no-focus"); err != nil {
		t.Fatalf("open a window from another client: %v\n%s", err, out)
	}
	watchAbsent("compare view")
	sendKeys(t, term, "d")
	waitScreen(t, term, "the compare view did not show its own message", "Mark two attempts with m, then d diffs them")
	saveArtifact(t, term, dir, "compare-own-message")
	t.Logf("frames in %s", dir)
}

// TestFanSurvivesADaemonRestart: a fan's sessions come back from kill-server
// and a restore still in their group and still managed, so the review diffs
// against the fan's base and compare lists both attempts. The worktree rows
// after the restore and the compare view are saved under artifactDir.
//
// How this could pass wrongly, written down first: the restore might not
// have run when the rows are read, so the rows are polled until both
// sessions are back; and a group read from the branch name alone would pass
// the rows check, so compare is opened too, which needs the managed mark.
func TestFanSurvivesADaemonRestart(t *testing.T) {
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "rs")
	dir := artifactDir(t)

	if out, err := tuiosCLI(t, base, "kill-server"); err != nil {
		t.Fatalf("kill-server: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new", "after", "--detach"); err != nil {
		t.Fatalf("start the daemon again: %v\n%s", err, out)
	}
	var rows []map[string]any
	deadline := time.Now().Add(30 * time.Second)
	for {
		rows = worktreeRows(t, base, "--group", "try/rs")
		managed := 0
		for _, r := range rows {
			if r["group"] == "try/rs" && r["managed"] == true {
				managed++
			}
		}
		if managed == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the fan did not come back in its group and managed: %v", rows)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if data, err := json.MarshalIndent(rows, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "worktree-rows-after-restart.json"), data, 0o644)
	}

	term := attachIn(t, base, session, startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened after the restart", "Review", "vs main", "M README")
	sendKeys(t, term, "w")
	waitScreen(t, term, "compare found no fan after the restart", "Compare  try/rs in repo, 2 attempts", "repo-try-rs ", session)
	saveArtifact(t, term, dir, "compare-after-restart")
	t.Logf("artifacts in %s", dir)
}

// TestReviewWrappedNoteIsOneStop: a note too long for the diff column wraps
// onto several rows, and the cursor takes it as one row. j lands on its first
// row and the mark is drawn there; the next j goes to the line after the note
// rather than onto its second row, and k comes back to its first row. The
// frames are saved under artifactDir.
//
// How this could pass wrongly, written down first: the note might fit on one
// row at this width, so the test checks that its last word is on a later row
// than its first; a note on the last row gives j nowhere to go, so it sits on
// line 1 with line 2 after it; and a mark elsewhere on screen would be
// counted, so the mark is asserted on exactly one row.
//
// Negative control: with ReviewMove stepping one row at a time, j from the
// note's first row stays inside the note and the wait for line 2 times out.
func TestReviewWrappedNoteIsOneStop(t *testing.T) {
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "wn")
	dir := artifactDir(t)
	if out, err := tuiosCLI(t, base, "review", "note", "-s", session, "README:1",
		"firstword of a long note that wraps onto more rows than one in this narrow column so the cursor takes it whole lastword"); err != nil {
		t.Fatalf("review note: %v: %s", err, out)
	}

	term := attachIn(t, base, session, startOpts{cols: 80, rows: 24})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "M README", "firstword", "lastword", "retry three times", "esc close")

	lines := func() []string { return strings.Split(term.Snapshot(), "\n") }
	rowOf := func(word string) int {
		for i, l := range lines() {
			if strings.Contains(l, word) {
				return i
			}
		}
		return -1
	}
	markRow := func() int {
		t.Helper()
		row := -1
		for i, l := range lines() {
			if strings.Contains(l, "›") {
				if row >= 0 {
					t.Fatalf("the mark is on more than one row\n%s", term.Snapshot())
				}
				row = i
			}
		}
		return row
	}
	if first, last := rowOf("firstword"), rowOf("lastword"); last <= first {
		t.Fatalf("the note did not wrap: first word on row %d, last on row %d\n%s", first, last, term.Snapshot())
	}
	waitMark := func(what string, want func() int) {
		t.Helper()
		deadline := time.Now().Add(uiTimeout)
		for markRow() != want() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: mark on row %d, want row %d\n%s", what, markRow(), want(), term.Snapshot())
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	// The hunk header, the context line, then the note on it.
	sendKeys(t, term, "j", "j")
	waitMark("j onto the note", func() int { return rowOf("firstword") })
	saveArtifact(t, term, dir, "note-selected")
	sendKeys(t, term, "j")
	waitMark("j past the note", func() int { return rowOf("retry three times") })
	sendKeys(t, term, "k")
	waitMark("k back onto the note", func() int { return rowOf("firstword") })
	saveArtifact(t, term, dir, "note-selected-again")
	t.Logf("frames in %s", dir)
}

// TestReviewNarrowSplitNoticeGoesWithTheSplit asks for the split view on an
// 80 column screen, where two columns do not fit, and then for one column
// again. The status line says the split does not fit, and it has to stop
// saying so once one column is back: it used to stay for the notification's
// whole six seconds over the unified view it had just recommended.
//
// How this could pass wrongly, written down first:
//   - The notice could never appear, and then its going proves nothing, so
//     it is waited for first.
//   - It fades on its own after six seconds, so the wait for it to go is
//     two seconds, well inside that.
//
// Negative control: without the statusID reset in ReviewToggleSplit, the
// notice is still on screen two seconds after the second s.
func TestReviewNarrowSplitNoticeGoesWithTheSplit(t *testing.T) {
	const notice = "Too narrow for two columns"
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "nn")
	term := attachIn(t, base, session, startOpts{cols: 80, rows: 24})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "M README", "esc close")
	sendKeys(t, term, "s")
	waitScreen(t, term, "s on a narrow column did not say the split does not fit", notice)
	sendKeys(t, term, "s")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), notice)
	}, 2*time.Second); err != nil {
		t.Fatalf("back on one column, the status line still says the split does not fit: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, artifactDir(t), "review-unified-again")
}

// TestReviewFooterKeepsItsRightMargin opens the split view at 116 columns,
// where its keys fill the footer to within a cell, and one more cell of room
// would let them fill it to the edge. The width moves with the keys the
// footer offers: it was 120 columns before the stage key joined them. The footer kept a cell of
// margin on the left only, so a strip that fitted to the cell ran into the
// frame: "esc close│". The frame is saved under artifactDir.
//
// How this could pass wrongly, written down first:
//   - The view could be unified, whose keys are two cells shorter and leave
//     room either way, so the test waits for "s unified", which only the
//     split view offers.
//   - The footer could lose its last key instead, so the line has to end in
//     "esc close" before the margin.
//
// Negative control: with reviewHints fitting against width-1, the footer
// line ends "esc close│" and the test fails.
func TestReviewFooterKeepsItsRightMargin(t *testing.T) {
	base, repo := fanFixture(t)
	session := reviewFan(t, base, repo, "fm")
	term := attachIn(t, base, session, startOpts{cols: 116, rows: 40})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "M README", "s split")
	sendKeys(t, term, "s")
	waitScreen(t, term, "s did not switch to the split view", "s unified", "esc close")
	saveArtifact(t, term, artifactDir(t), "review-split-footer")
	s := term.Screen()
	// The last hint is esc close, and at least one cell of margin is left
	// before the frame. How many more depends on which hints fit.
	line := strings.TrimSuffix(strings.TrimRight(s.Line(rowWith(s, "esc close")), " "), "│")
	if !strings.HasSuffix(strings.TrimRight(line, " "), "esc close") || !strings.HasSuffix(line, " ") {
		t.Fatalf("the footer does not end in a cell of margin before the frame: %q\n%s", line, term.Snapshot())
	}
}

// TestReviewFileKeysFollowTheirBindings binds review_next_file to n and
// review_prev_file to q in [keybindings.review] (#585), opens a review of
// two changed files, and moves between them with the bound keys. The doctor
// names q, which the overlay reads itself, and nothing else.
//
// How this could pass wrongly, written down first:
//   - The second file could already be shown. The test waits for the first
//     file's diff and requires the second's to be absent before n.
//   - The default } could still work next to n. } is pressed first, and the
//     first file must still be shown half a second later.
//   - n could move by a hunk, not a file. Each file has one hunk, so the
//     next hunk is in the next file too. n is checked against the footer,
//     which names the action bound to it.
//   - q could close the overlay as before. The test requires q to bring the
//     first file back with the overlay still open, and esc to close it.
//
// [review] focus = "files" opens the review with the file list focused
// (#1375), and set-config review.focus diff opens the next one on the diff.
// How that could pass wrongly:
//   - The footer could name the list's keys while j still moves the diff.
//     j must show the second file, which a diff cursor on the first file's
//     one hunk never does, and k the first again.
//   - The setting could be read once, at start. set-config changes it on the
//     attached client, and the next review must open on the diff, where j
//     keeps the first file.
//   - set-config could take any word. sideways must be refused.
//
// A review with no changes opens on the side focus names too, and r keeps
// the side the person moved the keys to. How that could pass wrongly:
//   - r could reset the keys to the configured side, which would look kept
//     whenever the side moved to is the configured one. The check runs with
//     focus = "diff" and the keys moved to the list.
//   - The empty review could open on the list only because the last review
//     left the keys there. It opens on the diff with focus = "diff" first,
//     then on the list with focus = "files".
//
// [review] scope = "uncommitted" (#1472) opens a review on the changes not
// yet committed. How that could pass wrongly:
//   - The worktree could have nothing committed, so the base and the
//     uncommitted diff are the same. README is committed first, and the
//     review must show ZETA without README, then both after u.
//   - Only the attached client could read the setting. A new client at
//     truecolor and one at 16 colours must open on ZETA alone too.
//   - set-config could take any word. sideways must be refused.
//
// u, the base line and r keep the side that has the keys: the one focus
// picked, or the one tab moved them to. How that could pass wrongly:
//   - The side could follow whether the list is empty. With focus = "files"
//     the review opens on an empty uncommitted scope and must be on the
//     list, and u to the base with files must keep it there.
//   - u could reset the keys to the configured side, which looks kept while
//     the side is the configured one. After tab to the diff, u to the empty
//     scope, u back and the base line must all keep the diff.
//   - The keys could stay only because nothing was read. Each step waits for
//     the changes of its scope first.
//   - The read could reset the place, so the cursor jumps to the first file.
//     u from ZETA alone must keep ZETA, which sorts after README.
//
// Negative control (NEGATIVE_CONTROLS.md): with applyReviewDiff opening a
// review with no files on the diff, the empty review opens on the diff with
// focus = "files".
func TestReviewFileKeysFollowTheirBindings(t *testing.T) {
	base, repo := fanFixture(t)
	writeConfig(t, base, "[review]\nfocus = \"files\"\n\n[keybindings.review]\nreview_next_file = [\"n\"]\nreview_prev_file = [\"q\"]\n")

	out, err := tuiosCLI(t, base, "keybinds", "doctor", "--json")
	if err != nil {
		t.Fatalf("keybinds doctor --json: %v\n%s", err, out)
	}
	var rep struct {
		ReviewProblems []struct {
			Action string `json:"action"`
			Key    string `json:"key"`
		} `json:"review_problems"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &rep); err != nil {
		t.Fatalf("keybinds doctor --json is not JSON: %v\n%s", err, out)
	}
	if p := rep.ReviewProblems; len(p) != 1 || p[0].Action != "review_prev_file" || p[0].Key != "q" {
		t.Fatalf("the doctor reports %+v, want review_prev_file on q only", p)
	}
	text, err := tuiosCLI(t, base, "keybinds", "doctor")
	if err != nil {
		t.Fatalf("keybinds doctor: %v\n%s", err, text)
	}
	for _, want := range []string{"1 review key used twice", "REVIEW KEYS", "[review.review_prev_file]"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text report does not show %q:\n%s", want, text)
		}
	}

	session, path := reviewFanAt(t, base, repo, "rk")
	if err := os.WriteFile(filepath.Join(path, "README"), []byte("hello\nretry three times\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "ZETA"), []byte("zeta line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const first, second = "retry three times", "zeta line"
	shows := func(want, not string) func(tuitest.Screen) bool {
		return func(s tuitest.Screen) bool {
			text := s.Text()
			return strings.Contains(text, want) && !strings.Contains(text, not)
		}
	}

	term := attachIn(t, base, session, startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "2 files", "README", "ZETA", "n next file")
	if err := term.WaitFor(shows(first, second), uiTimeout); err != nil {
		t.Fatalf("the review did not open on README alone: %v\n%s", err, term.Snapshot())
	}
	waitScreen(t, term, "the review did not open on the file list with focus = files", "open file", "tab diff")
	saveFrame(t, term, "review-opens-on-files")
	sendKeys(t, term, "j")
	if err := term.WaitFor(shows(second, first), uiTimeout); err != nil {
		t.Fatalf("j did not move the file list to ZETA: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "k")
	if err := term.WaitFor(shows(first, second), uiTimeout); err != nil {
		t.Fatalf("k did not move the file list back to README: %v\n%s", err, term.Snapshot())
	}
	onDiff := func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "c note") && !strings.Contains(text, "open file")
	}
	sendKeys(t, term, tuitest.Tab)
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("tab did not move the keys to the diff: %v\n%s", err, term.Snapshot())
	}

	sendKeys(t, term, "}")
	time.Sleep(500 * time.Millisecond)
	if !shows(first, second)(term.Screen()) {
		t.Fatalf("} moved to the next file after review_next_file was bound to n\n%s", term.Snapshot())
	}
	sendKeys(t, term, "n")
	if err := term.WaitFor(shows(second, first), uiTimeout); err != nil {
		t.Fatalf("n did not move to the next file: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "review-rebound-next-file")
	sendKeys(t, term, "q")
	if err := term.WaitFor(shows(first, second), uiTimeout); err != nil {
		t.Fatalf("q did not move back to the first file: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "n next file")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not close the review: %v\n%s", err, term.Snapshot())
	}
	alive(t, term, "after the rebound review keys")

	if out, err := tuiosCLI(t, base, "set-config", "review.focus", "sideways", "-s", session); err == nil {
		t.Fatalf("set-config took review.focus sideways:\n%s", out)
	}
	if out, err := tuiosCLI(t, base, "set-config", "review.focus", "diff", "-s", session); err != nil {
		t.Fatalf("set-config review.focus diff: %v\n%s", err, out)
	}
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened again", "2 files", "n next file")
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("the second review did not open on the diff: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitFor(shows(first, second), uiTimeout); err != nil {
		t.Fatalf("the second review did not open on README alone: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "j")
	time.Sleep(500 * time.Millisecond)
	if !shows(first, second)(term.Screen()) {
		t.Fatalf("j moved through the files after set-config review.focus diff\n%s", term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "n next file")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not close the second review: %v\n%s", err, term.Snapshot())
	}

	gitOut(t, path, "checkout", "--", "README")
	if err := os.Remove(filepath.Join(path, "ZETA")); err != nil {
		t.Fatal(err)
	}
	onList := func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "open file") }
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the empty review never opened", "No changes against", "esc close")
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("the empty review did not open on the diff: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Tab)
	if err := term.WaitFor(onList, uiTimeout); err != nil {
		t.Fatalf("tab did not move the keys to the empty list: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "r")
	time.Sleep(time.Second)
	if !onList(term.Screen()) {
		t.Fatalf("r moved the keys off the empty list\n%s", term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "No changes against")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not close the empty review: %v\n%s", err, term.Snapshot())
	}

	if out, err := tuiosCLI(t, base, "set-config", "review.focus", "files", "-s", session); err != nil {
		t.Fatalf("set-config review.focus files: %v\n%s", err, out)
	}
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the empty review never opened again", "No changes against", "esc close")
	if err := term.WaitFor(onList, uiTimeout); err != nil {
		t.Fatalf("the empty review opened on the diff with focus = files: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "review-empty-opens-on-files")
	sendKeys(t, term, tuitest.Esc)

	// [review] scope = "uncommitted" (#1472): README is committed in the
	// worktree and ZETA is not. A review opens on ZETA alone, and u shows both.
	if err := os.WriteFile(filepath.Join(path, "README"), []byte("hello\nretry three times\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, path, "commit", "-q", "-am", "retry")
	if err := os.WriteFile(filepath.Join(path, "ZETA"), []byte("zeta line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "set-config", "review.scope", "sideways", "-s", session); err == nil {
		t.Fatalf("set-config took review.scope sideways:\n%s", out)
	}
	if out, err := tuiosCLI(t, base, "set-config", "review.scope", "uncommitted", "-s", session); err != nil {
		t.Fatalf("set-config review.scope uncommitted: %v\n%s", err, out)
	}
	uncommitted := func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "1 file") && strings.Contains(text, "uncommitted only") &&
			strings.Contains(text, "ZETA") && !strings.Contains(text, "README")
	}
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	if err := term.WaitFor(uncommitted, uiTimeout); err != nil {
		t.Fatalf("the review with scope = uncommitted did not open on ZETA alone: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "u")
	waitScreen(t, term, "u did not show the changes since the base", "2 files", "README", "ZETA", "u uncommitted only")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return onList(s) && shows(second, first)(s) }, uiTimeout); err != nil {
		t.Fatalf("u did not keep the list focused on ZETA: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)

	// The frames: a fresh client at truecolor and at 16 colours reads the
	// setting from config.toml, which set-config wrote.
	for _, d := range chromeDepths {
		if d.name == "256" {
			continue
		}
		c := attachIn(t, base, session, startOpts{cols: 120, rows: 32, env: d.env})
		sendKeys(t, c, tuitest.Ctrl('b'), "v")
		if err := c.WaitFor(uncommitted, uiTimeout); err != nil {
			t.Fatalf("%s: a new client's review did not open on ZETA alone: %v\n%s", d.name, err, c.Snapshot())
		}
		waitScreen(t, c, d.name+": the footer does not offer the changes since the base", "u since base")
		dir := artifactDir(t)
		saveArtifact(t, c, dir, "review-scope-uncommitted-"+d.name)
		savePNG(t, c.Screen(), shot.XTermPalette(), dir, "review-scope-uncommitted-"+d.name)
		sendKeys(t, c, tuitest.Esc)
	}

	// u, the base line and r keep the side that has the keys. ZETA is
	// committed, so the uncommitted scope is empty.
	testutil.Git(t, path, "add", "ZETA")
	testutil.Git(t, path, "commit", "-q", "-m", "zeta")
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the empty uncommitted review never opened", "No uncommitted changes")
	if err := term.WaitFor(onList, uiTimeout); err != nil {
		t.Fatalf("the empty uncommitted review opened on the diff with focus = files: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "review-empty-uncommitted-on-files")
	sendKeys(t, term, "u")
	waitScreen(t, term, "u did not show the changes since the base", "2 files", "vs main", "README", "ZETA")
	if err := term.WaitFor(onList, uiTimeout); err != nil {
		t.Fatalf("u moved the keys off the list focus = files picked: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Tab)
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("tab did not move the keys to the diff: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "u")
	waitScreen(t, term, "u did not go back to the uncommitted changes", "No uncommitted changes")
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("u to the empty scope moved the keys off the diff tab picked: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "review-scope-switch-keeps-the-diff")
	sendKeys(t, term, "u")
	waitScreen(t, term, "u did not show the changes since the base again", "2 files", "vs main", "README", "ZETA")
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("u back to the base moved the keys off the diff tab picked: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "r")
	stayTrue(t, "r on the same scope keeps the keys on the diff", time.Second, func() (bool, string) {
		s := term.Screen()
		return onDiff(s) && strings.Contains(s.Text(), "2 files"), term.Snapshot()
	})
	sendKeys(t, term, "b")
	waitScreen(t, term, "b did not open the base line on main", "Base: main")
	sendKeys(t, term, tuitest.Ctrl('w'), "HEAD~1")
	sendKeys(t, term, tuitest.Enter)
	waitScreen(t, term, "the base line did not show the changes since HEAD~1", "1 file", "vs HEAD~1", "ZETA")
	if err := term.WaitFor(onDiff, uiTimeout); err != nil {
		t.Fatalf("the base line moved the keys off the diff tab picked: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)
}

// TestReviewOverlayStagesAHunk stages one hunk of three from the review
// overlay, unstages it, undoes both steps, and stages and unstages the whole
// file, all with the overlay's keys on a plain repository. After each step
// git diff --cached holds exactly the lines of what the key named, the hunk
// headers say which hunks are staged, and the working file keeps its bytes.
//
// How this could pass wrongly, written down first:
//   - The mark could be drawn on every hunk, or on none. The test counts the
//     header rows that say staged and requires the one of the middle hunk.
//   - The mark could be read from the staged diff without carrying its lines
//     into the working file. The first hunk adds a line, so the middle hunk
//     sits one line lower in the working file than in the index, and a mark
//     read without that step is never drawn.
//   - The key could stage more than the hunk. The cached diff is compared
//     line by line, and the other two changes must be absent.
//   - Undo could do nothing and the next step still pass. Each z is checked
//     against the cached diff it must give back.
//   - partly staged could never be drawn. The last hunk is staged, one more
//     of its lines is changed in the working file, and after r its header
//     must say partly staged.
//
// The frames, as text and PNG, are saved under artifactDir, and the cached
// diff after each step is in cached.txt there.
//
// Negative control (NEGATIVE_CONTROLS.md): with reviewIndexToWork returning
// the index line as it is, the wait for the staged mark times out.
func TestReviewOverlayStagesAHunk(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	dir := artifactDir(t)

	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	file := filepath.Join(repo, "list.txt")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", "list.txt")
	testutil.Git(t, repo, "commit", "-q", "-m", "list")

	// Hunk 1 adds a line after line 01, hunk 2 changes line 15 and hunk 3
	// changes line 28.
	changed := slices.Clone(lines)
	changed[14] = "LINE 15"
	changed[27] = "LINE 28"
	changed = slices.Insert(changed, 1, "added at the top")
	work := strings.Join(changed, "\n") + "\n"
	if err := os.WriteFile(file, []byte(work), 0o644); err != nil {
		t.Fatal(err)
	}

	var log strings.Builder
	t.Cleanup(func() {
		if err := os.WriteFile(filepath.Join(dir, "cached.txt"), []byte(log.String()), 0o644); err != nil {
			t.Logf("save the cached diffs: %v", err)
		}
	})
	// cached waits for git diff --cached to hold exactly want, its added and
	// removed lines in order, and checks the working file kept its bytes.
	cached := func(step string, want ...string) {
		t.Helper()
		var got []string
		deadline := time.Now().Add(uiTimeout)
		for {
			out := testutil.Git(t, repo, "diff", "--cached", "-U0")
			got = got[:0]
			for l := range strings.SplitSeq(out, "\n") {
				if (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-")) && !strings.HasPrefix(l, "+++") && !strings.HasPrefix(l, "---") {
					got = append(got, l)
				}
			}
			if slices.Equal(got, want) {
				fmt.Fprintf(&log, "## %s\n%s\n\n", step, out)
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: git diff --cached holds %q, want %q", step, got, want)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if got := readFile(t, file); got != work {
			t.Fatalf("%s: list.txt changed in the working tree:\n%s", step, got)
		}
	}
	var term *tuitest.Terminal
	// marks waits for the hunk headers that say staged to be exactly want,
	// each named by the start of its old side.
	marks := func(step string, want ...string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			var got []string
			for l := range strings.SplitSeq(s.Text(), "\n") {
				if !strings.Contains(l, "@@") || !strings.Contains(l, " staged") {
					continue
				}
				for _, w := range []string{"-1,", "-12,", "-25,"} {
					if strings.Contains(l, "@@ "+w) {
						got = append(got, w)
					}
				}
			}
			return slices.Equal(got, want)
		}, uiTimeout); err != nil {
			t.Fatalf("%s: the staged hunks are not %q: %v\n%s", step, want, err, term.Snapshot())
		}
	}

	if out, err := tuiosCLIIn(t, base, repo, "new", "rs", "--detach"); err != nil {
		t.Fatalf("new session in the repository: %v: %s", err, out)
	}
	term = attachIn(t, base, "rs", startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "list.txt", "LINE 15", "a stage")
	cached("before any key")

	// The cursor starts on the first hunk. ] moves to the middle one.
	sendKeys(t, term, "]", "a")
	marks("a on the middle hunk", "-12,")
	waitScreen(t, term, "the stage was not reported", "Hunk staged", "d unstage", "z undo")
	cached("a on the middle hunk", "-line 15", "+LINE 15")
	saveArtifact(t, term, dir, "review-stage-hunk")
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "review-stage-hunk")

	sendKeys(t, term, "d")
	marks("d on the middle hunk")
	cached("d on the middle hunk")

	sendKeys(t, term, "z")
	marks("z after d", "-12,")
	cached("z after d", "-line 15", "+LINE 15")

	sendKeys(t, term, "z")
	marks("z after a")
	cached("z after a")

	sendKeys(t, term, "A")
	marks("A on the file", "-1,", "-12,", "-25,")
	cached("A on the file", "+added at the top", "-line 15", "+LINE 15", "-line 28", "+LINE 28")
	saveArtifact(t, term, dir, "review-stage-file")
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "review-stage-file")

	sendKeys(t, term, "D")
	marks("D on the file")
	cached("D on the file")

	// Stage the last hunk, then change one more of its lines in the working
	// file: after r the hunk is partly staged, and d takes the staged part
	// out again.
	sendKeys(t, term, "]", "a")
	marks("a on the last hunk", "-25,")
	cached("a on the last hunk", "-line 28", "+LINE 28")
	changed[29] = "LINE 29"
	work = strings.Join(changed, "\n") + "\n"
	if err := os.WriteFile(file, []byte(work), 0o644); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, "r")
	waitScreen(t, term, "the last hunk never read as partly staged", "LINE 29", "partly staged")
	marks("r after a change in the last hunk", "-25,")
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "review-partly-staged")
	sendKeys(t, term, "d")
	marks("d on the partly staged hunk")
	cached("d on the partly staged hunk")

	sendKeys(t, term, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "esc close")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not close the review: %v\n%s", err, term.Snapshot())
	}
}

// With the file list focused, h and l scroll the list's paths and leave the
// diff where it is (#1581). The path is wider than the list, which shows its
// end, and the file's one line is wider than the diff column. How that could
// pass wrongly:
//   - l could scroll the code as before while the list looks the same. The
//     line's start must stay on screen after l.
//   - The path's start could be shown somewhere else, such as a header. It
//     must be off screen before h, and on screen after it.
//   - h could reach the start only for the first step. Two steps of h must
//     show the very first directory.
func TestReviewListKeysScrollThePaths(t *testing.T) {
	base, repo := fanFixture(t)
	writeConfig(t, base, "[review]\nfocus = \"files\"\n")
	session, path := reviewFanAt(t, base, repo, "rx")
	const dir = "startdir/second/third/fourth/fifth/sixth/seventh/eighth/ninth"
	if err := os.MkdirAll(filepath.Join(path, dir), 0o755); err != nil {
		t.Fatal(err)
	}
	line := "LINESTART " + strings.Repeat("wide ", 60) + "LINEEND\n"
	if err := os.WriteFile(filepath.Join(path, dir, "tenth_file.txt"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	term := attachIn(t, base, session, startOpts{})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened on the list", "Review", "tenth_file.txt", "LINESTART", "open file")
	if strings.Contains(term.Screen().Text(), "startdir") {
		t.Fatalf("the list shows the start of a path wider than it before h\n%s", term.Snapshot())
	}
	sendKeys(t, term, "l", tuitest.Right)
	time.Sleep(500 * time.Millisecond)
	if !strings.Contains(term.Screen().Text(), "LINESTART") {
		t.Fatalf("l scrolled the diff while the file list had the keys\n%s", term.Snapshot())
	}
	sendKeys(t, term, "h", tuitest.Left, "h", "h", "h", "h", "h", "h")
	waitScreen(t, term, "h did not scroll the list back to the start of the path", "startdir/", "LINESTART")
	saveFrame(t, term, "review-list-scrolled")

	sendKeys(t, term, tuitest.Tab, "l")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return !strings.Contains(text, "LINESTART") && !strings.Contains(text, "startdir")
	}, uiTimeout); err != nil {
		t.Fatalf("with the diff focused, l did not scroll the code or the list kept its scroll: %v\n%s", err, term.Snapshot())
	}
}
