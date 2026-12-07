package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeAntigravityTranscript(t *testing.T, home, sid string, records []map[string]any) string {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", sid, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "transcript_full.jsonl")
	var b strings.Builder
	for _, rec := range records {
		line, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func agyUserStep(idx int, at time.Time, text string) map[string]any {
	return map[string]any{
		"step_index": idx,
		"source":     "USER_EXPLICIT",
		"type":       "USER_INPUT",
		"status":     "DONE",
		"created_at": at.UTC().Format(time.RFC3339),
		"content":    "<USER_REQUEST>\n" + text + "\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: " + at.UTC().Format(time.RFC3339) + ".\n</ADDITIONAL_METADATA>",
	}
}

func agyReplyStep(idx int, at time.Time, content string) map[string]any {
	return map[string]any{
		"step_index": idx,
		"source":     "MODEL",
		"type":       "PLANNER_RESPONSE",
		"status":     "DONE",
		"created_at": at.UTC().Format(time.RFC3339),
		"content":    content,
	}
}

// TestAskTranscriptReplyReadsAntigravityLateJoin verifies that ask-agent reads
// the reply from a transcript that joined during the turn (as happens on a
// fresh Antigravity CLI pane where PreInvocation only fires after the first
// prompt is submitted and transcript_full.jsonl is created).
func TestAskTranscriptReplyReadsAntigravityLateJoin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	sess := makeSessionWithWindow(t, d, "agy-late")
	win := sess.GetState().Windows[0].ID

	mark := d.askTranscriptMark(sess, win)
	if mark.joined {
		t.Fatal("fresh pane should not be joined before PreInvocation")
	}

	const sid = "5c3fe49c-42f8-44ff-a1ac-8a668318f149"
	const question = "which model are you, and what is your working directory?"
	const answer = "Gemini 4 Neon, working in /tmp/demo."
	submittedAt := time.Now().UTC()
	writeAntigravityTranscript(t, home, sid, []map[string]any{
		agyUserStep(0, submittedAt, question),
		agyReplyStep(1, submittedAt, answer),
	})
	res := result(t, callVerb(t, c, "set-agent-session", map[string]any{
		"session":          "agy-late",
		"window":           "0",
		"harness":          "antigravity",
		"agent_session_id": sid,
	}))
	if res["applied"] != true {
		t.Fatalf("set-agent-session was not applied: %v", res)
	}

	reply, ok := d.askTranscriptReply(sess, win, mark, submittedAt, question)
	if !ok {
		t.Fatal("askTranscriptReply returned ok=false for a transcript joined during the turn")
	}
	if reply != answer {
		t.Fatalf("askTranscriptReply = %q, want %q", reply, answer)
	}
}

// TestAskTranscriptReplyLateJoinIgnoresStaleTurn verifies that when a pane
// joins an existing transcript mid-ask (such as a resumed Antigravity
// conversation), readAskReply does not return an older turn's answer before
// the new prompt and reply are written.
func TestAskTranscriptReplyLateJoinIgnoresStaleTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	sess := makeSessionWithWindow(t, d, "agy-resume")
	win := sess.GetState().Windows[0].ID

	mark := d.askTranscriptMark(sess, win)
	if mark.joined {
		t.Fatal("resumed pane should not be joined before PreInvocation")
	}

	const sid = "7a2be01c-1111-4444-8888-1234567890ab"
	now := time.Now().UTC()
	oldAt := now.Add(-5 * time.Minute)
	writeAntigravityTranscript(t, home, sid, []map[string]any{
		agyUserStep(0, oldAt, "status?"),
		agyReplyStep(1, oldAt, "stale answer from five minutes ago"),
	})
	res := result(t, callVerb(t, c, "set-agent-session", map[string]any{
		"session":          "agy-resume",
		"window":           "0",
		"harness":          "antigravity",
		"agent_session_id": sid,
	}))
	if res["applied"] != true {
		t.Fatalf("set-agent-session was not applied: %v", res)
	}

	if got, ok := d.readAskReply(sess, win, mark, now, "status?"); ok {
		t.Fatalf("late-join read returned stale identical-prompt reply %q", got)
	}
	if got, ok := d.readAskReply(sess, win, mark, now, "different question"); ok {
		t.Fatalf("late-join read returned stale different-prompt reply %q", got)
	}

	writeAntigravityTranscript(t, home, sid, []map[string]any{
		agyUserStep(0, now, "earlier question in same second"),
		agyReplyStep(1, now, "stale same-second answer"),
	})
	if got, ok := d.readAskReply(sess, win, mark, now, "status?"); ok {
		t.Fatalf("late-join read returned stale same-second reply %q", got)
	}

	writeAntigravityTranscript(t, home, sid, []map[string]any{
		agyUserStep(0, oldAt, "status?"),
		agyReplyStep(1, oldAt, "stale answer from five minutes ago"),
		agyUserStep(2, now, "status?"),
		agyReplyStep(3, now, "fresh answer for this ask"),
	})
	got, ok := d.readAskReply(sess, win, mark, now, "status?")
	if !ok || got != "fresh answer for this ask" {
		t.Fatalf("late-join read = (%q, %v), want (%q, true)", got, ok, "fresh answer for this ask")
	}
}

// TestAskTranscriptReplyUnjoinedReturnsImmediately verifies that an unjoined
// pane with no transcript does not wait askTranscriptWait before falling back
// to screen capture.
func TestAskTranscriptReplyUnjoinedReturnsImmediately(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "no-transcript")
	win := sess.GetState().Windows[0].ID

	start := time.Now()
	reply, ok := d.askTranscriptReply(sess, win, askMark{}, start, "hello")
	elapsed := time.Since(start)
	if ok || reply != "" {
		t.Fatalf("unjoined pane returned (%q, %v), want (\"\", false)", reply, ok)
	}
	if elapsed >= askTranscriptWait/2 {
		t.Fatalf("unjoined pane waited %v before returning", elapsed)
	}
}

// TestAskTranscriptReplyAlreadyJoinedAntigravity verifies that subsequent asks
// on an already-joined Antigravity pane return only the new turn's assistant
// text and skip thinking, tool calls and tool results.
func TestAskTranscriptReplyAlreadyJoinedAntigravity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	sess := makeSessionWithWindow(t, d, "agy-turn2")
	win := sess.GetState().Windows[0].ID

	const sid = "9b3cf02d-2222-4444-8888-abcdefabcdef"
	t1 := time.Now().UTC().Add(-time.Minute)
	writeAntigravityTranscript(t, home, sid, []map[string]any{
		agyUserStep(0, t1, "first question"),
		agyReplyStep(1, t1, "first answer"),
	})
	res := result(t, callVerb(t, c, "set-agent-session", map[string]any{
		"session":          "agy-turn2",
		"window":           "0",
		"harness":          "antigravity",
		"agent_session_id": sid,
	}))
	if res["applied"] != true {
		t.Fatalf("set-agent-session was not applied: %v", res)
	}

	mark := d.askTranscriptMark(sess, win)
	if !mark.joined || mark.cursor == "" {
		t.Fatalf("expected joined mark with cursor, got %+v", mark)
	}

	t2 := time.Now().UTC()
	writeAntigravityTranscript(t, home, sid, []map[string]any{
		agyUserStep(0, t1, "first question"),
		agyReplyStep(1, t1, "first answer"),
		agyUserStep(2, t2, "second question"),
		{
			"step_index": 3,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"status":     "DONE",
			"created_at": t2.Format(time.RFC3339),
			"thinking":   "checking cwd",
			"tool_calls": []map[string]any{{"name": "run_command", "args": map[string]any{"CommandLine": "pwd"}}},
		},
		{
			"step_index": 4,
			"source":     "MODEL",
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": t2.Format(time.RFC3339),
			"content":    "Created At: " + t2.Format(time.RFC3339) + "\nCommand exited with code 0.\n\nCommand output:\n/tmp/demo\n",
		},
		agyReplyStep(5, t2, "second answer"),
	})

	reply, ok := d.askTranscriptReply(sess, win, mark, t2, "second question")
	if !ok || reply != "second answer" {
		t.Fatalf("turn 2 reply = (%q, %v), want (%q, true)", reply, ok, "second answer")
	}
}
