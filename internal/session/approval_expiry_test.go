package session

import (
	"testing"
	"time"
)

func TestExpiredHoldRejectsLateAndRepeatedAnswers(t *testing.T) {
	a := newAttentionStore(func(streamEvent) {}, func() uint64 { return 0 })
	a.openLocked(attentionKey(AttentionApproval, "s", "w", 0), AttentionItem{Kind: AttentionApproval, Session: "s", Window: "w"})
	h, why := a.startHold(holdSpec{session: "s", window: "w", summary: "test", options: []string{ApprovalOnce, ApprovalDeny}, expires: time.Now().Add(-time.Second)})
	if h == nil {
		t.Fatal(why)
	}
	for _, choice := range []string{ApprovalOnce, ApprovalDeny} {
		out, _, applied, err := a.answer(h.id, choice, "", "human", "test", nil, "", "", nil)
		if err != nil || applied || out.Reason != approvalEndTimeout || out.Decision != "" {
			t.Errorf("%s returned %+v applied %t error %v", choice, out, applied, err)
		}
	}
	select {
	case got := <-h.done:
		if got.Reason != approvalEndTimeout {
			t.Errorf("hook received %+v", got)
		}
	default:
		t.Fatal("hook did not receive timeout")
	}
	if len(h.done) != 0 || a.endHold(h.id, approvalOutcome{Reason: approvalEndTimeout}) {
		t.Fatal("settled twice")
	}
}
