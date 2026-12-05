package tuie2e

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

type hsSession struct {
	Name   string `json:"name"`
	Accent string `json:"accent"`
}

func hsSessions(t *testing.T, base string) []hsSession {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-sessions", "--json")
	if err != nil {
		t.Fatalf("list-sessions: %v\n%s", err, out)
	}
	var list []hsSession
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("read list-sessions: %v\n%s", err, out)
	}
	return list
}

func hsNames(t *testing.T, base string) []string {
	t.Helper()
	var names []string
	for _, s := range hsSessions(t, base) {
		names = append(names, s.Name)
	}
	return names
}

func hsPaused(t *testing.T, base, sess string) bool {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"session": sess})
	out, err := tuiosCLI(t, base, "call", "get-task-dispatch", string(params))
	if err != nil {
		t.Fatalf("get-task-dispatch: %v\n%s", err, out)
	}
	var st struct {
		Paused bool `json:"paused"`
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("read get-task-dispatch: %v\n%s", err, out)
	}
	return st.Paused
}

// TestHeadlessSessionActions: with no TUI client, run-command runs the
// session, dispatch and screenshot actions through the verbs that do the same
// work: reorder_up and reorder_down (set-session-order), set_session_accent
// (set-session-accent), dispatch_pause and dispatch_resume
// (set-task-dispatch), screenshot_window (screenshot, of the focused pane),
// kill_session_next and kill_session_quit (kill-session). Each step is read
// back with list-sessions, get-task-dispatch or the file on disk. The
// transcript goes to headless-sessions.txt.
//
// How this could pass wrongly, written down first:
//   - A reorder could answer an order and keep the old one. list-sessions
//     must list the new order, and a step back must restore it.
//   - Dispatch starts unpaused, so a pause that did nothing would show as
//     unpaused; the test reads paused true after the pause and false after
//     the resume.
//   - A screenshot could answer a path with no file. The file must exist and
//     start with the PNG signature.
//   - kill_session_next could name the next session and kill nothing. The
//     killed session must be gone from list-sessions, and the next one must
//     be the one after it in the order.
func TestHeadlessSessionActions(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	r := &hpRig{t: t, base: base, sess: "s1"}
	defer r.save("headless-sessions.txt")
	for _, name := range []string{"s1", "s2", "s3"} {
		if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", name, err, out)
		}
	}
	start := hsNames(t, base)
	if !slices.Equal(start, []string{"s1", "s2", "s3"}) {
		t.Fatalf("the sessions start in the order %v, want [s1 s2 s3]", start)
	}

	r.fileRefused("first in the list already", "reorder_up")
	r.fileOK("reorder_down")
	if got := hsNames(t, base); !slices.Equal(got, []string{"s2", "s1", "s3"}) {
		t.Fatalf("after reorder_down of s1, list-sessions lists %v, want [s2 s1 s3]", got)
	}
	r.fileOK("reorder_up")
	if got := hsNames(t, base); !slices.Equal(got, start) {
		t.Fatalf("after reorder_up of s1, list-sessions lists %v, want %v", got, start)
	}

	r.must("set_session_accent", "blue")
	for _, s := range hsSessions(t, base) {
		if s.Name == "s1" && s.Accent != "blue" {
			t.Fatalf("after set_session_accent blue, s1 has the accent %q", s.Accent)
		}
	}
	r.fileRefused("takes the accent", "set_session_accent")

	if hsPaused(t, base, "s1") {
		t.Fatal("task dispatch is paused before dispatch_pause")
	}
	r.fileOK("dispatch_pause")
	if !hsPaused(t, base, "s1") {
		t.Fatal("dispatch_pause did not pause task dispatch")
	}
	r.fileOK("dispatch_resume")
	if hsPaused(t, base, "s1") {
		t.Fatal("dispatch_resume did not start task dispatch again")
	}

	shot := r.fileOK("screenshot_window")
	path, _ := shot["path"].(string)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("screenshot_window answered path %q, which cannot be read: %v", path, err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatalf("screenshot_window wrote %s, which is not a PNG", path)
	}

	r.fileRefused("takes no arguments", "Action", "kill_session_quit", "extra")
	if res := r.fileOK("kill_session_next"); res["killed"] != "s1" || res["next"] != "s2" {
		t.Fatalf("kill_session_next answered %v, want killed s1 and next s2", res)
	}
	if got := hsNames(t, base); !slices.Equal(got, []string{"s2", "s3"}) {
		t.Fatalf("after kill_session_next, list-sessions lists %v, want [s2 s3]", got)
	}
	r.sess = "s3"
	r.fileOK("kill_session_quit")
	if got := hsNames(t, base); !slices.Equal(got, []string{"s2"}) {
		t.Fatalf("after kill_session_quit, list-sessions lists %v, want [s2]", got)
	}
}
