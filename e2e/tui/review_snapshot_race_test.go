package tuie2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestTurnStartSnapshotDuringAWrite: the turn start of an agent's turn takes
// a snapshot of the repository in the background, while the agent and the
// person can write files. A snapshot that holds a file in a state it had
// only for a moment of a write makes the checkpoint at the end of the turn
// add every line of the file again: each hunk of the review then says "turn
// 2", or "turn 2 ?", also the lines of turn 1.
//
// Turn 1 edits line 10 of main.go. Each case stops git in the middle of the
// turn start snapshot of turn 2: a clean filter in the global git config
// blocks on a read until the test lets it go. testutil.GitRepo points
// GIT_CONFIG_GLOBAL at a file of the test, which the daemon inherits, and
// the daemon trusts a filter of the global config. The test changes the work tree while git is stopped, so the
// change lands inside the snapshot for certain, with no sleep:
//
//   - truncated: main.go is truncated and held open. git reads it empty.
//     The test then writes main.go and closes it, as a program that saves
//     in place does.
//   - deleted and made again: main.go is deleted. git records it as
//     deleted, then stops on zz.txt, which comes after it. The test then
//     makes main.go again, as git checkout does.
//
// The write edits line 50, the Edit of turn 2.
//
// How it could pass wrongly, written down first:
//   - The filter could never run, so the snapshot never sees the write. The
//     case fails when the filter was not reached.
//   - The turn start could be skipped. The case waits for its log line.
//   - The review could show no chips. Each hunk must say its own turn with
//     no "?".
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TestTurnStartSnapshotDuringAWrite").
func TestTurnStartSnapshotDuringAWrite(t *testing.T) {
	t.Run("truncated", func(t *testing.T) {
		snapshotDuringAWrite(t, "main.go", true, func(r *writeRace) func() {
			w, err := os.OpenFile(r.file, os.O_WRONLY|os.O_TRUNC, 0)
			if err != nil {
				t.Fatal(err)
			}
			return func() {
				if _, err := w.Write(r.content()); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	})
	t.Run("deleted and made again", func(t *testing.T) {
		snapshotDuringAWrite(t, "zz.txt", false, func(r *writeRace) func() {
			if err := os.Remove(r.file); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(r.repo, "zz.txt"), []byte("zz changed\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := os.WriteFile(r.file, r.content(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	})
}

type writeRace struct {
	repo, file string
	lines      map[int]string
}

func (r *writeRace) content() []byte {
	var b strings.Builder
	for i := 1; i <= 80; i++ {
		if s, ok := r.lines[i]; ok {
			b.WriteString(s)
		} else {
			fmt.Fprintf(&b, "line %d", i)
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func snapshotDuringAWrite(t *testing.T, held string, empty bool, before func(*writeRace) func()) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	r := &writeRace{repo: testutil.GitRepo(t), lines: map[int]string{}}
	r.file = filepath.Join(r.repo, "main.go")
	stage := t.TempDir()
	replace := func() {
		t.Helper()
		tmp := filepath.Join(stage, "main.go")
		if err := os.WriteFile(tmp, r.content(), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, r.file); err != nil {
			t.Fatal(err)
		}
	}
	replace()
	if err := os.WriteFile(filepath.Join(r.repo, "zz.txt"), []byte("zz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, r.repo, "add", "main.go", "zz.txt")
	testutil.Git(t, r.repo, "commit", "-q", "-m", "main")

	hold := t.TempDir()
	reached, release := filepath.Join(hold, "reached"), filepath.Join(hold, "release")
	for _, p := range []string{reached, release} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	armed, holding := filepath.Join(hold, "armed"), filepath.Join(hold, "held")
	when := "true"
	if empty {
		when = `[ ! -s "$buf" ]`
	}
	filter := filepath.Join(hold, "filter")
	script := fmt.Sprintf(`#!/bin/sh
buf=$(mktemp %[1]s/in.XXXXXX) || exit 1
cat > "$buf"
if %[6]s && [ -e %[2]s ] && mkdir %[3]s 2>/dev/null; then
	echo reached > %[4]s
	read go < %[5]s
fi
cat "$buf"
rm -f "$buf"
`, shq(hold), shq(armed), shq(holding), shq(reached), shq(release), when)
	if err := os.WriteFile(filter, []byte(script), 0o755); err != nil { //nolint:gosec // an executable filter
		t.Fatal(err)
	}
	global, err := os.OpenFile(os.Getenv("GIT_CONFIG_GLOBAL"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(global, "[filter \"hold\"]\n\tclean = %s\n", filter); err != nil {
		t.Fatal(err)
	}
	if err := global.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.repo, ".git", "info", "attributes"), []byte(held+" filter=hold\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if out, err := tuiosCLIIn(t, base, r.repo, "new", "agent", "--detach"); err != nil {
		t.Fatalf("new session in the repository: %v: %s", err, out)
	}
	cli := func(args ...string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	tpath := filepath.Join(atProjects(base), "work", "c1d2e3f4.jsonl")
	if err := os.MkdirAll(filepath.Dir(tpath), 0o700); err != nil {
		t.Fatal(err)
	}
	var recs bytes.Buffer
	n := 0
	record := func(rec map[string]any) {
		t.Helper()
		rec["uuid"] = fmt.Sprintf("u%d", n)
		rec["isSidechain"] = false
		rec["timestamp"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		n++
		b, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		recs.Write(b)
		recs.WriteByte('\n')
		if err := os.WriteFile(tpath, recs.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(from, to string) {
		t.Helper()
		id := fmt.Sprintf("toolu_%d", n)
		record(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": "Edit", "input": map[string]any{"file_path": r.file, "old_string": from, "new_string": to}},
		}}})
		record(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"},
		}}})
	}
	record(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "Do the thing."}})
	hook := exec.Command(tuiosBin, "agent-hook", "claude-code", "--session", "agent", "--window", "0")
	hook.Dir = workDirIn(t, base)
	hook.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		hook.Env = append(hook.Env, key+"="+xdgDir(base, key))
	}
	hook.Stdin = bytes.NewReader(hookPayload(tpath, "c1d2e3f4"))
	if out, err := hook.CombinedOutput(); err != nil {
		t.Fatalf("agent-hook SessionStart: %v\n%s", err, out)
	}

	daemonLog := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log")
	started := 0
	begin := func() {
		t.Helper()
		cli("set-agent-state", "working", "-s", "agent", "--harness", "claude-code")
		started++
	}
	snapped := func() {
		t.Helper()
		waitUntil(t, fmt.Sprintf("turn start %d is looked at", started), uiTimeout, func() (bool, string) {
			b, _ := os.ReadFile(daemonLog)
			return strings.Count(string(b), "Turn start of window") >= started, string(b)
		})
	}
	end := func(turn int) {
		t.Helper()
		cli("set-agent-state", "done", "-s", "agent", "--harness", "claude-code", "-m", fmt.Sprintf("turn %d", turn))
		waitUntil(t, fmt.Sprintf("checkpoint %d is taken", turn), uiTimeout, func() (bool, string) {
			out, _ := tuiosCLI(t, base, "call", "list-checkpoints", `{"session":"agent"}`)
			var got struct {
				Checkpoints []struct{} `json:"checkpoints"`
			}
			_ = json.Unmarshal([]byte(out), &got)
			return len(got.Checkpoints) >= turn, out
		})
	}

	begin()
	snapped()
	r.lines[10] = "line 10 TURN1-EDIT"
	replace()
	edit("line 10", r.lines[10])
	end(1)

	if err := os.WriteFile(armed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	finish := before(r)
	begin()
	got := make(chan error, 1)
	go func() {
		_, err := os.ReadFile(reached)
		got <- err
	}()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(scaled(uiTimeout)):
		t.Fatalf("ASSERTION: the turn start never read %s through the filter\n%s", held, readOr(daemonLog))
	}
	r.lines[50] = "line 50 TURN2-EDIT"
	finish()
	if err := os.WriteFile(release, []byte("go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapped()
	edit("line 50", r.lines[50])
	end(2)

	term := attachIn(t, base, "agent", startOpts{cols: 150, rows: 60})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never opened", "Review", "TURN1-EDIT", "TURN2-EDIT")
	chipOf := func(s tuitest.Screen, hunkLine string) string {
		row, _, ok := textAt(s, hunkLine, 0)
		for y := row - 1; ok && y >= 0 && y > row-6; y-- {
			if strings.Contains(s.Line(y), "@@") {
				return s.Line(y)
			}
		}
		return ""
	}
	for _, c := range []struct{ line, turn string }{
		{"TURN1-EDIT", "turn 1"},
		{"TURN2-EDIT", "turn 2"},
	} {
		ok := func(ch string) bool { return strings.Contains(ch, c.turn) && !strings.Contains(ch, "?") }
		if err := term.WaitFor(func(s tuitest.Screen) bool { return ok(chipOf(s, c.line)) }, uiTimeout); err != nil {
			t.Errorf("ASSERTION: the hunk of %s does not say %s with no ?: %v\n%s", c.line, c.turn, err, term.Snapshot())
		}
	}
	art := artifactDir(t)
	saveArtifact(t, term, art, "1-turn-chips")
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "1-turn-chips")
}
