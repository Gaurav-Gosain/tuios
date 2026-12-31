package session

import (
	"testing"
	"time"
)

func TestQueuedTurnReply(t *testing.T) {
	p := recordedAgent(t, "codex")
	sp := p.d.manager.SocketPath()
	c := dialVerb(t, sp)
	nonce := attachTUI(t, sp, "proof").HumanNonce()
	report := func(state AgentState) {
		if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: "codex"}); err != nil {
			t.Fatal(err)
		}
	}
	report(AgentStateWorking)
	args := map[string]any{"session": "proof", "window": p.window, "human_nonce": nonce}
	var ids []string
	for _, text := range []string{"first", "second", "third"} {
		args["text"] = text
		ids = append(ids, result(t, callP(c, t, "queue-prompt", args))["id"].(string))
	}
	args["text"], args["replace_id"], args["original"] = "updated", ids[1], "second"
	if got := result(t, callP(c, t, "queue-prompt", args)); got["id"] != ids[1] {
		t.Fatal(got)
	}
	mustRefuse(t, callP(c, t, "queue-prompt", args), ErrVerbConditionFailed, "a stale edit")
	delete(args, "original")
	delete(args, "replace_id")
	args["queued_id"] = ids[1]
	args["expect"] = map[string]any{"harness": "codex", "no_question": true}
	report(AgentStateNeedsInput)
	mustRefuse(t, callP(c, t, "steer-agent", args), ErrVerbConditionFailed, "a question")
	report(AgentStateWorking)
	paintPane(t, p.pty, "› unfinished work\r\n  ? for shortcuts")
	mustRefuse(t, callP(c, t, "steer-agent", args), ErrVerbAgentBlocked, "a human draft")
	if p.d.queue.count(p.window) != 3 || p.received() != "" {
		t.Fatal("a refusal changed the queue or the pane")
	}
	paintPane(t, p.pty, "• Working (2s • esc to interrupt)\r\n› \x1b[2mAsk Codex to do anything\x1b[0m\r\n  ? for shortcuts")
	result(t, callP(c, t, "steer-agent", args))
	mustRefuse(t, callP(c, t, "steer-agent", args), ErrVerbConditionFailed, "a second send")
	eventually(t, "only the selected message arrives", time.Second, func() bool { return p.received() == bracketedPasteStart+"updated"+bracketedPasteEnd+"\r" })
	q := &p.d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	left := q.panes[p.window].entries
	if len(left) != 2 || left[0].id != ids[0] || left[1].id != ids[2] {
		t.Fatal("changed the remaining order")
	}
}

func TestEditOfATaggedReplyKeepsItsRetryGuard(t *testing.T) {
	p := recordedAgent(t, "codex")
	sp := p.d.manager.SocketPath()
	c := dialVerb(t, sp)
	nonce := attachTUI(t, sp, "proof").HumanNonce()
	if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	send := map[string]any{"session": "proof", "window": p.window, "human_nonce": nonce, "text": "first", "client_id": "once"}
	id := result(t, callP(c, t, "queue-prompt", send))["id"]
	edit := map[string]any{"session": "proof", "window": p.window, "human_nonce": nonce, "text": "changed", "replace_id": id, "original": "first"}
	if got := result(t, callP(c, t, "queue-prompt", edit)); got["id"] != id {
		t.Fatalf("the edit answered %v, want the ID %v", got, id)
	}
	if got := result(t, callP(c, t, "queue-prompt", send)); got["duplicate"] != true || got["id"] != id {
		t.Fatalf("a retry of the first send answered %v, want a duplicate of %v", got, id)
	}
	q := &p.d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	left := q.panes[p.window].entries
	if len(left) != 1 || left[0].text != "changed" {
		t.Fatalf("the queue holds %d messages, want only the changed one", len(left))
	}
}
