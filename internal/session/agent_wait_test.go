package session

import (
	"strings"
	"testing"
	"time"
)

func TestDraftWaitOnFirstSend(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+strings.Replace(proofClaudeBox, "❯", "❯ h", 1)+"cat > \"$out\"\n")
	p.typed("h")
	out, err := p.d.sendAgentMessage(nil, sendAgentMessageParams{Session: "proof", To: p.window, Text: "first"}, false)
	if err != nil {
		t.Fatal(err)
	}
	wait, ok := out["wait"].(*AgentWait)
	if !ok || wait.Code != "prompt_box_text" || wait.Since <= 0 {
		t.Fatalf("missing draft wait: %v", out)
	}
	eventually(t, "the queue records the wait", 5*time.Second, func() bool { return p.d.queue.deliveryWait(p.window) != nil })
}

func TestSmallPaneHoldsMail(t *testing.T) {
	p := newSmallClaude(t, 7, smallClaudeTop)
	out, err := p.d.sendAgentMessage(nil, sendAgentMessageParams{Session: "proof", To: p.window, Text: "first"}, false)
	if err != nil {
		t.Fatal(err)
	}
	wait, ok := out["wait"].(*AgentWait)
	if !ok || wait.Code != "pane_too_small" || wait.Since <= 0 {
		t.Fatalf("missing size wait: %v", out)
	}
	p.mail("second")
	q := &p.d.queue
	eventually(t, "the queue records the wait", 5*time.Second, func() bool {
		w := q.deliveryWait(p.window)
		return w != nil && w.Code == "pane_too_small" && w.Since > 0
	})
	check := func() bool {
		for _, it := range attentionOf(p.d, p.window) {
			if it.Kind == AttentionNotice && !it.NeedsYou() && !it.CanKeepDraft && it.Count == 2 && it.Summary == "The pane is too small to deliver 2 messages." {
				return true
			}
		}
		return false
	}
	if check() || q.draftHeld(p.window) {
		t.Fatal("the size notice came early or the pane claims a draft")
	}
	eventually(t, "the size notice counts both messages", queueDraftSurface+5*time.Second, check)
	if got := p.received(); got != "" {
		t.Fatalf("the agent got %q before the box appeared", got)
	}
	if err := p.pty.Resize(80, 24); err != nil {
		t.Fatal(err)
	}
	paintPane(t, p.pty, "\x1b[2J\x1b[H"+proofBox+"\r\n❯\r\n"+proofBox+"\r\n")
	eventually(t, "the queue resumes after resize", 8*time.Second, func() bool {
		return !check() && q.deliveryWait(p.window) == nil && strings.HasSuffix(p.received(), "\r")
	})
}

func TestSmallPaneWaitChangesCause(t *testing.T) {
	e := &queueEntry{state: queueWaiting}
	q := agentQueues{panes: map[string]*paneQueue{"w": {entries: []*queueEntry{e}}}}
	e.waitsFor(mailHeldBox)
	e.waitAt = time.Now().Add(-queueUnknownSurface)
	if !e.askNow() {
		t.Fatal("the old wait has no notice")
	}
	e.waitsFor(mailHeldCut)
	if e.asked || time.Since(e.waitAt) >= queueDraftSurface {
		t.Fatal("a size wait inherited the old notice")
	}
	e.waitAt = time.Now().Add(-queueUnknownSurface)
	w := q.deliveryWait("w")
	if w == nil || w.Code != "pane_too_small" || e.askNow() {
		t.Fatal("a cut box must show only the size notice")
	}
	e.waitsFor(mailHeldSmall)
	if e.waitAt.UnixMilli() != w.Since {
		t.Fatal("the size wait started again")
	}
	e.waitsFor(mailHeldScreen)
	if q.deliveryWait("w") != nil || e.askNow() {
		t.Fatal("a menu inherited the size wait")
	}
}

func TestSmallPaneReadAgent(t *testing.T) {
	d, _, sess, c, _, w := queueFixture(t)
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "one", "previous", "answer"))
	e := &queueEntry{state: queueWaiting}
	e.waitsFor(mailHeldSmall)
	d.queue.mu.Lock()
	if d.queue.panes == nil {
		d.queue.panes = make(map[string]*paneQueue)
	}
	d.queue.panes[w] = &paneQueue{entries: []*queueEntry{e}}
	d.queue.mu.Unlock()
	reply := result(t, callP(c, t, "read-agent", map[string]any{"session": "work", "window": w, "earlier": true}))
	wait, ok := reply["wait"].(map[string]any)
	if !ok || wait["code"] != "pane_too_small" || wait["since"] == nil {
		t.Fatalf("read-agent did not explain the wait: %v", reply)
	}
}
