package session

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func setAgentState(t *testing.T, c *verbConn, session, window, state, kind, message string) {
	t.Helper()
	params := map[string]any{"session": session, "window": window, "state": state}
	if kind != "" {
		params["kind"] = kind
	}
	if message != "" {
		params["message"] = message
	}
	raw, _ := json.Marshal(params)
	result(t, c.call(t, fmt.Sprintf(`{"id":1,"verb":"set-agent-state","params":%s}`, raw)))
}

func listAttention(t *testing.T, c *verbConn, params string) ([]map[string]any, map[string]any) {
	t.Helper()
	if params == "" {
		params = "{}"
	}
	res := result(t, c.call(t, `{"id":1,"verb":"list-attention","params":`+params+`}`))
	raw, _ := res["items"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		out = append(out, it.(map[string]any))
	}
	return out, res
}

func waitAttention(t *testing.T, c *verbConn, why string, pred func([]map[string]any) bool) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second * testDeadlineScale)
	for {
		items, _ := listAttention(t, c, "")
		if pred(items) {
			return items
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: the Inbox holds %v", why, items)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func hasKind(kind, window string) func([]map[string]any) bool {
	return func(items []map[string]any) bool {
		for _, it := range items {
			if it["kind"] == kind && (window == "" || it["window"] == window) {
				return true
			}
		}
		return false
	}
}

func isEmpty(items []map[string]any) bool { return len(items) == 0 }

// TestInboxEventsResumeFromAListing holds the contract the client relies on:
// list, then subscribe after the listing's seq, and nothing is missed or
// repeated.
func TestInboxEventsResumeFromAListing(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, _ := twoWindowSession(t, d, "work")
	c := dialVerb(t, sp)

	_, res := listAttention(t, c, "")
	seq := uint64(res["seq"].(float64))
	boot := res["boot_id"].(string)

	setAgentState(t, c, "work", a, "needs_input", "approval", "ok?")

	sub := dialVerb(t, sp)
	ack := result(t, sub.call(t, fmt.Sprintf(`{"id":1,"verb":"subscribe","params":{"types":["attention"],"after_seq":%d,"boot_id":%q}}`, seq, boot)))
	if ack["replayed"] != float64(1) {
		t.Fatalf("the resume replayed %v attention events, want 1", ack["replayed"])
	}
	ev := readStreamEvent(t, sub)
	att, _ := ev["attention"].(map[string]any)
	if ev["type"] != EventAttention || ev["action"] != AttentionOpened || att["kind"] != AttentionApproval || ev["session"] != "work" || ev["window"] != a {
		t.Fatalf("replayed %v", ev)
	}

	setAgentState(t, c, "work", a, "working", "", "")
	ev = readStreamEvent(t, sub)
	att, _ = ev["attention"].(map[string]any)
	if ev["action"] != AttentionClosed || att["closed"] != AttentionClosedResolved {
		t.Fatalf("live close was %v", ev)
	}
}

func readStreamEvent(t *testing.T, c *verbConn) map[string]any {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second * testDeadlineScale))
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read event: %v", err)
	}
	var ev map[string]any
	if err := json.Unmarshal(line, &ev); err != nil {
		t.Fatalf("decode event %q: %v", line, err)
	}
	return ev
}

// TestInboxDismissIsForThePerson covers who may clear the queue: a caller with
// no attach nonce is refused, and a client attached right now is not.
func TestInboxDismissIsForThePerson(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, _ := twoWindowSession(t, d, "work")
	makeSessionWithWindow(t, d, "other")
	c := dialVerb(t, sp)

	setAgentState(t, c, "work", a, "working", "", "")
	setAgentState(t, c, "work", a, "done", "", "finished the refactor")
	items := waitAttention(t, c, "a finished turn", hasKind(AttentionFinished, a))
	id := items[0]["id"].(string)

	for _, nonce := range []string{"", "0123456789abcdef0123456789abcdef"} {
		resp := c.call(t, fmt.Sprintf(`{"id":1,"verb":"dismiss-attention","params":{"id":%q,"human_nonce":%q}}`, id, nonce))
		if code := errCode(t, resp); code != ErrVerbNotHuman {
			t.Fatalf("dismiss with nonce %q answered %s, want %s", nonce, code, ErrVerbNotHuman)
		}
	}

	tui := attachTUI(t, sp, "other")
	res := result(t, c.call(t, fmt.Sprintf(`{"id":1,"verb":"dismiss-attention","params":{"id":%q,"human_nonce":%q}}`, id, tui.HumanNonce())))
	if res["dismissed"] != true || res["kind"] != AttentionFinished {
		t.Errorf("dismiss answered %v", res)
	}
	if items, _ := listAttention(t, c, ""); len(items) != 0 {
		t.Errorf("the dismissed item is still listed: %v", items)
	}
	for _, w := range sess.GetState().Windows {
		if w.ID == a && sess.finishedUnread(&w) {
			t.Errorf("finished_unread is still true after the dismiss")
		}
	}

	resp := c.call(t, fmt.Sprintf(`{"id":1,"verb":"dismiss-attention","params":{"id":%q,"human_nonce":%q}}`, id, tui.HumanNonce()))
	if code := errCode(t, resp); code != ErrVerbInvalidParams {
		t.Errorf("a second dismiss answered %s", code)
	}
}

// TestInboxSurvivesADaemonRestart restarts a real daemon over the same state
// directory: the finished turn nobody looked at and the unread mail are still
// waiting, and the approval, whose prompt died with its process, is not. New
// mail opens a thread of its own.
func TestInboxSurvivesADaemonRestart(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))

	start := func() (*Daemon, *verbConn) {
		d := NewDaemon(&DaemonConfig{Version: "test"})
		if err := d.Start(); err != nil {
			t.Fatalf("daemon Start: %v", err)
		}
		sp, err := GetSocketPath()
		if err != nil {
			t.Fatalf("GetSocketPath: %v", err)
		}
		return d, dialVerb(t, sp)
	}

	d, c := start()
	_, a, b := twoWindowSession(t, d, "work")
	setAgentState(t, c, "work", a, "working", "", "")
	setAgentState(t, c, "work", a, "done", "", "all green")
	setAgentState(t, c, "work", b, "needs_input", "approval", "ok?")
	sendJSON(t, c, 1, map[string]any{"session": "work", "to": AgentInboxHuman, "from": a, "text": "before the restart"})
	before := waitAttention(t, c, "three items", func(items []map[string]any) bool { return len(items) == 3 })
	var finishedID string
	for _, it := range before {
		if it["kind"] == AttentionFinished {
			finishedID = it["id"].(string)
		}
	}
	_ = c.conn.Close()
	d.Stop()

	d2, c2 := start()
	t.Cleanup(d2.Stop)
	items, _ := listAttention(t, c2, "")
	summaries := map[any]any{}
	for _, it := range items {
		summaries[it["kind"]] = it["summary"]
		if it["window"] != a || it["kind"] == AttentionFinished && it["id"] != finishedID {
			t.Errorf("after a restart the Inbox holds %v", it)
		}
	}
	if len(items) != 2 || summaries[AttentionFinished] != "all green" || summaries[AttentionMail] != "before the restart" {
		t.Fatalf("after a restart the Inbox holds %v, want the finished item %s and the mail", items, finishedID)
	}

	sendJSON(t, c2, 1, map[string]any{"session": "work", "to": AgentInboxHuman, "from": a, "text": "after the restart"})
	items = waitAttention(t, c2, "new mail", func(items []map[string]any) bool { return len(items) == 3 })
	for _, it := range items {
		if it["kind"] == AttentionMail && it["count"] != float64(1) {
			t.Errorf("a mail item after a restart is %v, want one item with count 1 for each thread", it)
		}
	}
}

// TestInboxFollowsANewKindOrMessage holds the case where the state stays
// needs_input and a later report says more: the screen tier's question becomes
// the hook's approval, and a new message replaces the summary.
func TestInboxFollowsANewKindOrMessage(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	w := sess.GetState().Windows[0].ID
	c := dialVerb(t, sp)

	setAgentState(t, c, "work", w, "needs_input", "question", "which branch?")
	first := waitAttention(t, c, "the question", hasKind(AttentionQuestion, w))
	id := first[0]["id"]

	setAgentState(t, c, "work", w, "needs_input", "approval", "approve Bash: rm -rf build")
	items := waitAttention(t, c, "the kind change", func(items []map[string]any) bool {
		return len(items) == 1 && items[0]["kind"] == AttentionApproval && items[0]["summary"] == "approve Bash: rm -rf build"
	})
	if items[0]["id"] != id || items[0]["since"] != first[0]["since"] {
		t.Errorf("the kind change replaced the item: before %v, after %v", first[0], items[0])
	}

	setAgentState(t, c, "work", w, "needs_input", "approval", "approve Edit: main.go")
	waitAttention(t, c, "the message change", func(items []map[string]any) bool {
		return len(items) == 1 && items[0]["kind"] == AttentionApproval && items[0]["summary"] == "approve Edit: main.go" && items[0]["id"] == id
	})

	setAgentState(t, c, "work", w, "errored", "", "rate limited")
	setAgentState(t, c, "work", w, "errored", "", "quota exceeded")
	waitAttention(t, c, "the errored message change", func(items []map[string]any) bool {
		return len(items) == 1 && items[0]["kind"] == AttentionErrored && items[0]["summary"] == "quota exceeded"
	})
}

func TestListAttentionParentAndRoot(t *testing.T) {
	target := AttentionSelectorTarget(AttentionItem{Host: "remote", Parent: &PaneRef{Window: "parent"}, Root: &PaneRef{Window: "root"}})
	if target.Parent != "parent" || target.Root != "root" {
		t.Fatal(target)
	}
	d, sp := startTestDaemon(t)
	sess, parent, child := twoWindowSession(t, d, "work")
	if err := sess.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if w := &st.Windows[i]; w.ID == child {
				w.StartedBy = &PaneRef{Session: "work", Window: parent}
				w.AgentLink = &AgentLink{Root: PaneRef{Session: "work", Window: "root1234"}}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.attention.openResume(AttentionItem{Window: child, Session: "work"})
	c := dialVerb(t, sp)
	for _, sel := range []string{"parent:" + parent, "root:root1234"} {
		items, _ := listAttention(t, c, `{"select":"`+sel+`"}`)
		if !hasKind(AttentionResume, child)(items) {
			t.Errorf("%s: %v", sel, items)
		}
	}
}

func TestHiddenCompletionFollowsWorkspaceMove(t *testing.T) {
	for _, sleeping := range []bool{true, false} {
		a, _, clock := lifecycleStore(t)
		a.noteSessionEvent("work", agentEvent("win", "working", "idle", "", "done", 0, 1))
		id := openItems(t, a)[0].ID
		if sleeping {
			if err := snooze(t, a, id, clock.now().Add(time.Minute).UnixNano()); err != nil {
				t.Fatal(err)
			}
		} else if _, ok := a.dismiss(id); !ok {
			t.Fatal("Could not dismiss the finished turn")
		}
		a.noteSessionEvent("work", SessionEvent{Type: EventWindowMoved, Window: "win", Workspace: 3})
		if sleeping {
			clock.add(2 * time.Minute)
			a.wakeDue()
		} else if _, err := a.restore(id); err != nil {
			t.Fatal(err)
		}
		rows := openItems(t, a)
		if len(rows) != 1 || rows[0].Workspace != 3 {
			t.Fatalf("The finished turn must show workspace 3. Got %v", rows)
		}
	}
}
