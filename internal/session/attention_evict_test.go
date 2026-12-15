package session

import (
	"fmt"
	"testing"
)

// TestMailFloodKeepsPendingApprovals floods the store with mail to human from
// one pane. A pending approval and the unread mail of another pane must stay
// open, and no item an agent waits on may close as evicted.
func TestMailFloodKeepsPendingApprovals(t *testing.T) {
	var events []streamEvent
	a := newAttentionStore(func(ev streamEvent) { events = append(events, ev) }, func() uint64 { return uint64(len(events)) })
	a.mu.Lock()
	a.upsertLocked(AttentionItem{Kind: AttentionApproval, Session: "work", Window: "agent", Summary: "approve Bash: rm -rf build/"})
	a.mu.Unlock()
	mail := func(from string, thread uint64) {
		a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: from, FromLabel: from, Session: "work", ThreadID: thread, Text: "hello"})
	}
	mail("other", 1)
	for i := range attentionMaxItems + 100 {
		mail("flood", uint64(i+2))
	}

	kinds := map[string]bool{}
	for _, it := range a.items {
		kinds[it.Kind+"/"+it.Window] = true
	}
	if !kinds[AttentionApproval+"/agent"] {
		t.Errorf("the pending approval left the store")
	}
	if !kinds[AttentionMail+"/other"] {
		t.Errorf("the unread mail of another pane left the store")
	}
	for _, ev := range events {
		if it := ev.Attention; it != nil && it.Closed == AttentionClosedEvicted && attentionWaits(it.Kind) {
			t.Errorf("an item an agent waits on closed as evicted: %s", fmt.Sprint(it.Kind))
		}
	}
}
