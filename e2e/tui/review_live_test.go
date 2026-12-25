package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestReviewIsLive opens the review with ctrl+b v and then changes the work
// tree from outside the client, as an agent or an editor would, with no key
// after the open: a new line shows up, lines added above the cursor leave the
// cursor's line where it is on screen, a new file joins the list, and a change
// made while a note is typed waits until the note is dropped.
//
// How it could pass wrongly, written down first:
//   - The diff could be read again on a timer. The header must say "live",
//     and an idle client with the review open is held to the idle budget in
//     TestIdleCostOfWatchedFilesStaysLow ("live review").
//   - The cursor could be kept by its index while the rows above it grew, so
//     it lands on another line. The line under it is found by its text, on
//     the same screen row as before. The diff is taller than the pane, so
//     the view can scroll to keep it there.
//   - A read could close the note editor or move its row. The editor's line
//     must still be there, and the new line must not show until it is gone.
//
// Artifact: a frame of each step under artifactDir, as text, styled text
// and PNG.
func TestReviewIsLive(t *testing.T) {
	base, repo := fanFixture(t)
	body := func(changed map[int]string, top []string) string {
		var b strings.Builder
		for _, s := range top {
			b.WriteString(s)
			b.WriteByte('\n')
		}
		for i := 1; i <= 60; i++ {
			if s, ok := changed[i]; ok {
				b.WriteString(s)
				b.WriteByte('\n')
				continue
			}
			fmt.Fprintf(&b, "line %d\n", i)
		}
		return b.String()
	}
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(repo, "main.go", body(nil, nil))
	testutil.Git(t, repo, "add", "main.go")
	testutil.Git(t, repo, "commit", "-q", "-m", "main")
	session, path := reviewFanAt(t, base, repo, "live")
	early := map[int]string{10: "line 10 CHANGED-10", 20: "line 20 CHANGED-20", 30: "line 30 CHANGED-30", 40: "line 40 CHANGED-40"}
	with := func(extra map[int]string) map[int]string {
		out := map[int]string{}
		for k, v := range early {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	write(path, "main.go", body(early, nil))

	const cols, rows = 140, 36
	term := attachIn(t, base, session, startOpts{cols: cols, rows: rows})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened live", "Review", "CHANGED-30", "● live")
	art := artifactDir(t)
	frame := func(name string) {
		t.Helper()
		saveArtifact(t, term, art, name)
		savePNG(t, term.Screen(), shot.XTermPalette(), art, name)
	}
	frame("1-open")
	until := func(what string, ok func(tuitest.Screen) bool) {
		t.Helper()
		if err := term.WaitFor(ok, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: %v\n%s", what, err, term.Snapshot())
		}
	}

	write(path, "main.go", body(with(map[int]string{50: "line 50 LIVE-50"}), nil))
	until("a line written outside the client never reached the counts", func(s tuitest.Screen) bool { return screenHas(s, "+5 -5") })
	frame("2-line-arrives")

	row, col := findText(t, term, "CHANGED-30")
	leftClick(t, term, col, row)
	cursorOn := func(s tuitest.Screen, y int) bool {
		line := s.Line(y)
		return strings.Contains(line, "CHANGED-30") && strings.Contains(line, "›")
	}
	until("a click never put the cursor on CHANGED-30", func(s tuitest.Screen) bool { return cursorOn(s, row) })
	write(path, "main.go", body(with(map[int]string{50: "line 50 LIVE-50"}), []string{"TOP-1", "TOP-2", "TOP-3"}))
	until("the lines added at the top never reached the counts", func(s tuitest.Screen) bool { return screenHas(s, "+8 -5") })
	if s := term.Screen(); !cursorOn(s, row) {
		t.Errorf("ASSERTION: lines added above the cursor moved it off CHANGED-30 on row %d\n%s", row, term.Snapshot())
	}
	frame("3-cursor-kept")

	write(path, "NEWFILE.txt", "made outside\n")
	until("a new file never joined the list", func(s tuitest.Screen) bool { return screenHas(s, "NEWFILE.txt", "+9 -5") })
	frame("4-new-file")

	hint := func(text string) {
		t.Helper()
		var x int
		footer := rows - 2
		until("the footer never showed "+text, func(s tuitest.Screen) bool {
			i := strings.Index(s.Line(footer), text)
			if i < 0 {
				return false
			}
			x = len([]rune(s.Line(footer)[:i]))
			return true
		})
		leftClick(t, term, x, footer)
	}
	hint("c note")
	until("c note never opened the editor", func(s tuitest.Screen) bool { return screenHas(s, "esc drop") })
	write(path, "main.go", body(with(map[int]string{50: "line 50 LIVE-50", 55: "line 55 HELD-55"}), []string{"TOP-1", "TOP-2", "TOP-3"}))
	held := time.Now().Add(time.Second)
	for time.Now().Before(held) {
		if s := term.Screen(); !screenHas(s, "+9 -5") || !screenHas(s, "esc drop") {
			t.Fatalf("ASSERTION: a change landed while a note was typed\n%s", term.Snapshot())
		}
		pause(t, "a change held for the note editor stays held", 100*time.Millisecond)
	}
	frame("5-held-for-note")
	hint("esc drop")
	until("the held change never landed once the note was dropped", func(s tuitest.Screen) bool { return screenHas(s, "+10 -6") })
	frame("6-held-lands")
}

// TestReviewIsLiveInAFolderWithNoChange opens the review on a worktree whose
// only change is at the top, then, from outside the client, edits a tracked
// file deep in a folder that has no change yet, and then adds a file next to
// it. Both must show up with no key pressed.
//
// How it could pass wrongly, written down first:
//   - The diff could be read again on a timer. The header must say "live",
//     and an idle client with the review open is held to the idle budget in
//     TestIdleCostOfWatchedFilesStaysLow ("live review").
//   - The deep edit could show only because something else woke the watcher.
//     Nothing at the top of the worktree changes after the open, and each
//     step waits for its own file.
//
// Artifact: a frame of each step under artifactDir, as text, styled text
// and PNG.
func TestReviewIsLiveInAFolderWithNoChange(t *testing.T) {
	base, repo := fanFixture(t)
	put := func(dir, name, text string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(repo, "main.go", "package main\n")
	put(repo, "pkg/deep/util.go", "package deep\n\nfunc One() int { return 1 }\n")
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "tree")
	session, path := reviewFanAt(t, base, repo, "folder")
	put(path, "main.go", "package main\n\n// TOP-CHANGE\n")

	term := attachIn(t, base, session, startOpts{cols: 140, rows: 36})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened live", "Review", "TOP-CHANGE", "● live")
	art := artifactDir(t)
	frame := func(name string) {
		t.Helper()
		saveArtifact(t, term, art, name)
		savePNG(t, term.Screen(), shot.XTermPalette(), art, name)
	}
	frame("1-open")
	until := func(what string, ok func(tuitest.Screen) bool) {
		t.Helper()
		if err := term.WaitFor(ok, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: %v\n%s", what, err, term.Snapshot())
		}
	}

	put(path, "pkg/deep/util.go", "package deep\n\nfunc One() int { return 11 }\n")
	until("an edit in a folder with no change never reached the review", func(s tuitest.Screen) bool { return screenHas(s, "util.go", "+3 -1") })
	frame("2-deep-edit")

	put(path, "pkg/deep/extra.go", "package deep\n")
	until("a new file in that folder never joined the list", func(s tuitest.Screen) bool { return screenHas(s, "extra.go", "+4 -1") })
	frame("3-deep-new-file")
}

// TestReviewDropsItsCacheWhenIdle opens the review on a worktree with a long
// file rewritten, closes it, and waits: the daemon keeps the file's old blob
// and diff while the review is read, and drops them once no client has read
// it for review_cache_idle_ms, so its memory goes back near where it was.
//
// How it could pass wrongly, written down first:
//   - The review could never load the long file, so there is nothing to
//     drop. The rewritten file's counts must be on screen before the close,
//     and the daemon's memory must grow while it is open.
//   - Memory could fall for another reason, such as the client detaching.
//     The client stays attached the whole time.
//
// Artifact: the daemon's memory before, open and after, in rss.txt under
// artifactDir.
func TestReviewDropsItsCacheWhenIdle(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads the daemon's memory from /proc")
	}
	setKnobs(t, "review_cache_idle_ms=1500")
	base, repo := fanFixture(t)
	var old, now strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&old, "\tv%d := a*%d + b // step %d of the long file\n", i, i, i)
		fmt.Fprintf(&now, "\tv%d := a*%d - b // stage %d of the long file\n", i, i, i)
	}
	if err := os.WriteFile(filepath.Join(repo, "long.go"), []byte(old.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "long")
	session, path := reviewFanAt(t, base, repo, "idle")
	if err := os.WriteFile(filepath.Join(path, "long.go"), []byte(now.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	term := attachIn(t, base, session, startOpts{cols: 140, rows: 36})
	pid := daemonPID(t, base)
	pause(t, "the daemon settles after the attach", time.Second)
	before := rssOf(t, pid)
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never showed the long file", "long.go", "+20000 -20000")
	open := rssOf(t, pid)
	sendKeys(t, term, tuitest.Esc, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !screenHas(s, "long.go") }, uiTimeout); err != nil {
		t.Fatalf("esc did not close the review: %v\n%s", err, term.Snapshot())
	}
	var after int
	const slack = 6 << 10
	waitUntil(t, "the daemon's memory went back near where it was before the review", 15*time.Second, func() (bool, string) {
		after = rssOf(t, pid)
		return after <= before+slack, fmt.Sprintf("before %d KiB, open %d KiB, now %d KiB", before, open, after)
	})
	report := fmt.Sprintf("before %d KiB\nopen %d KiB\nafter %d KiB\n", before, open, after)
	if err := os.WriteFile(filepath.Join(artifactDir(t), "rss.txt"), []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log(report)
	if open < before+slack {
		t.Errorf("ASSERTION: the daemon's memory did not grow with the long file open: before %d KiB, open %d KiB", before, open)
	}
}
