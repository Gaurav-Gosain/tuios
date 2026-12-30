package session

import (
	"strconv"
	"testing"
)

func TestInboxUndoDuringDeliveryRetry(t *testing.T) {
	a, _, _ := lifecycleStore(t)
	w := &WindowState{ID: "pane"}
	key := deliveryNoticeKey("work", w.ID)
	a.openDeliveryNotice("work", w, 1, DraftSummary(1), draftOffer{})
	id := a.byKey[key]
	if _, ok := a.dismiss(id); !ok {
		t.Fatal("Cannot dismiss")
	}
	for i := range attentionMaxItems {
		a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: "work", Window: strconv.Itoa(i)})
	}
	a.openDeliveryNotice("work", w, 2, DraftSummary(2), draftOffer{})
	if a.byKey[key] != "" {
		t.Fatal("Expected a full Inbox")
	}
	a.closeKeyLocked(attentionKey(AttentionQuestion, "work", "0", 0), AttentionClosedResolved)
	_, _ = a.restore(id)
	a.syncDeliveryNotice("work", w, 2, DraftSummary(2), draftOffer{}, false)
	if got := a.items[a.byKey[key]]; got == nil || got.Count != 2 {
		t.Errorf("After Undo and refresh the notice should show both messages. Got %+v", got)
	}
}
