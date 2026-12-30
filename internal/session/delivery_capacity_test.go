package session

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDeliveryNoticeReturnsWhenThereIsRoom(t *testing.T) {
	for _, scenario := range []string{"rejected", "evicted"} {
		t.Run(scenario, func(t *testing.T) {
			p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+strings.Replace(proofClaudeBox, "❯", "❯ h", 1)+"cat > \"$out\"\n")
			p.typed("h")
			p.mail("Check the tests")
			q, a := &p.d.queue, p.d.attention
			eventually(t, "draft hold", 5*time.Second, func() bool { return q.draftHeld(p.window) })
			q.mu.Lock()
			since := q.panes[p.window].draftSince
			q.mu.Unlock()
			refresh := func() { p.d.refreshDraft(p.window, since) }
			if scenario == "evicted" {
				refresh()
			}
			key := deliveryNoticeKey("proof", p.window)
			count := func(step string, want int) string {
				t.Helper()
				a.mu.Lock()
				defer a.mu.Unlock()
				n := 0
				for _, it := range a.items {
					if it.DeliveryNotice() && it.Window == p.window {
						n++
					}
				}
				t.Logf("%s: %d delivery notices", step, n)
				if n != want {
					t.Fatalf("want %d delivery notices", want)
				}
				return a.byKey[key]
			}
			if scenario == "evicted" {
				count("before filling", 1)
			}
			a.mu.Lock()
			for i := range attentionMaxItems {
				a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: "proof", Window: "ask" + strconv.Itoa(i), Summary: "Which version?"})
			}
			a.mu.Unlock()
			refresh()
			count("full", 0)
			refresh()
			count("still full", 0)
			a.mu.Lock()
			a.closeKeyLocked(attentionKey(AttentionQuestion, "proof", "ask0", 0), AttentionClosedResolved)
			a.mu.Unlock()
			refresh()
			id := count("one free place", 1)
			refresh()
			if count("next refresh", 1) != id {
				t.Fatal("a second notice replaced the first")
			}
			if err := snooze(t, a, id, time.Now().Add(time.Hour).UnixNano()); err != nil {
				t.Fatal(err)
			}
			refresh()
			count("snoozed", 0)
			if _, err := a.restore(id); err != nil {
				t.Fatal(err)
			}
			if _, ok := a.dismiss(id); !ok {
				t.Fatal("cannot dismiss")
			}
			refresh()
			count("dismissed", 0)
			if _, err := a.restore(id); err != nil {
				t.Fatal(err)
			}
			count("undo", 1)
			q.mu.Lock()
			q.unholdLocked(q.panes[p.window])
			q.mu.Unlock()
			p.d.publishQueued(p.window)
			refresh()
			count("late callback", 0)
			if p.received() != "" {
				t.Fatal("mail was typed over a draft")
			}
		})
	}
}

func TestDeliveryRetryDoesNotCycleOrReviveClosedPanes(t *testing.T) {
	a, _, clock := lifecycleStore(t)
	for i := range attentionMaxItems {
		a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: "work", Window: strconv.Itoa(i), Since: clock.now().UnixNano()})
	}
	sync := func(window string, n int, changed bool) {
		a.syncDeliveryNotice("work", &WindowState{ID: window}, n, SmallPaneSummary(n), draftOffer{}, changed)
	}
	for _, w := range []string{"a", "b", "c"} {
		sync(w, 1, true)
	}
	a.closeWindow("work", "c")
	a.closeKeyLocked(attentionKey(AttentionQuestion, "work", "0", 0), AttentionClosedResolved)
	clock.add(time.Second * 2)
	sync("c", 1, false)
	sync("a", 1, false)
	key := deliveryNoticeKey("work", "a")
	id := a.byKey[key]
	rev := a.rev
	sync("b", 1, false)
	sync("a", 1, false)
	if id == "" || a.rev != rev || a.byKey[key] != id {
		t.Fatalf("notices changed in a full inbox: %q, %d to %d", id, rev, a.rev)
	}
	a.closeKeyLocked(attentionKey(AttentionQuestion, "work", "1", 0), AttentionClosedResolved)
	clock.add(time.Second * 2)
	sync("b", 1, false)
	sync("a", 2, true)
	if a.byKey[deliveryNoticeKey("work", "b")] == "" || a.items[id].Count != 2 || len(a.retryDelivery) != 0 {
		t.Fatal("lost count change or second notice")
	}
	a.closeSession("work")
	if a.fullLocked() || len(a.retryDelivery) > 0 {
		t.Fatal("session left a notice")
	}
}

func TestDeliveryRetryFollowsARenamedSession(t *testing.T) {
	a, _, _ := lifecycleStore(t)
	for i := range attentionMaxItems {
		a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: "old", Window: strconv.Itoa(i)})
	}
	target := &WindowState{ID: "build"}
	a.openDeliveryNotice("old", target, 1, SmallPaneSummary(1), draftOffer{})
	a.renameSession("old", "new")
	a.closeWindow("new", "0")
	a.syncDeliveryNotice("new", target, 1, SmallPaneSummary(1), draftOffer{}, false)
	if len(a.retryDelivery) != 0 || a.byKey[deliveryNoticeKey("new", "build")] == "" {
		t.Fatal("the delivery notice did not follow the session")
	}
}
