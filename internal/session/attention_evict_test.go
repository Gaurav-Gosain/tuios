package session

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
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

func openKinds(a *attentionStore) map[string]bool {
	kinds := map[string]bool{}
	for _, it := range a.items {
		kinds[it.Kind+"/"+it.Window] = true
	}
	return kinds
}

func quietAttentionStore() *attentionStore {
	return newAttentionStore(func(streamEvent) {}, func() uint64 { return 0 })
}

// TestASourceThatFillsTheInboxPaysForIt: when the Inbox is full, room comes
// from the source with the most items, so many panes of one session or one Rex
// server cannot push out what other agents wait for or wrote.
func TestASourceThatFillsTheInboxPaysForIt(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  func(a *attentionStore, i int)
	}{
		{"mail from many panes", func(a *attentionStore, i int) {
			from := "pane" + strconv.Itoa(i/attentionMailPerSender)
			a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: from, FromLabel: from, Session: "flood", ThreadID: uint64(i + 100), Text: "hello"})
		}},
		{"blocks of one Rex server", func(a *attentionStore, i int) {
			ref := &RexRunRef{Server: "far", Block: strconv.Itoa(i)}
			a.noteRexRuns([]AttentionItem{{Kind: AttentionRexRun, Name: ref.Block, Rex: ref}}, nil, nil)
		}},
		{"approvals of one agent's children", func(a *attentionStore, i int) {
			w := "child" + strconv.Itoa(i)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.upsertLocked(AttentionItem{Kind: AttentionApproval, Session: "s" + w, Window: w, Summary: "x", Root: &PaneRef{Session: "flood", Window: "lead"}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := quietAttentionStore()
			put := func(it AttentionItem) {
				a.mu.Lock()
				defer a.mu.Unlock()
				a.upsertLocked(it)
			}
			put(AttentionItem{Kind: AttentionApproval, Session: "work", Window: "agent", Summary: "approve"})
			a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: "other", FromLabel: "other", Session: "work", ThreadID: 1, Text: "hello"})
			for i := range attentionMaxItems + 200 {
				tc.add(a, i)
			}
			put(AttentionItem{Kind: AttentionApproval, Session: "work", Window: "late", Summary: "approve"})
			ask, err := a.openAsk(AttentionItem{Session: "work", Window: "asks", Summary: "which?"}, true)
			if err != nil || ask == nil {
				t.Errorf("ASSERTION: a question of another agent was refused: %v", err)
			}
			kinds := openKinds(a)
			for _, want := range []string{AttentionApproval + "/agent", AttentionApproval + "/late", AttentionAsk + "/asks"} {
				if !kinds[want] {
					t.Errorf("ASSERTION: %s is not in the Inbox", want)
				}
			}
			if !kinds[AttentionMail+"/other"] {
				t.Error("ASSERTION: the unread mail of another agent left the Inbox")
			}
			if len(a.items) > attentionMaxItems+1 {
				t.Errorf("ASSERTION: the Inbox holds %d items", len(a.items))
			}
		})
	}
}

// TestAFullInboxSaysSo: an item that finds no room must not vanish without a
// word, because its agent waits for an answer.
func TestAFullInboxSaysSo(t *testing.T) {
	a := quietAttentionStore()
	put := func(session string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.upsertLocked(AttentionItem{Kind: AttentionApproval, Session: session, Window: "w" + session, Summary: "approve"})
	}
	for i := range attentionMaxItems + 50 {
		put(strconv.Itoa(i))
	}
	notices := 0
	for _, it := range a.items {
		if attentionNotice(it) && it.Name == attentionFullName {
			notices++
		}
	}
	if notices != 1 || len(a.items) != attentionMaxItems+1 {
		t.Fatalf("ASSERTION: %d items with %d notices, want a full Inbox and one notice", len(a.items), notices)
	}
	for i := range attentionMaxItems {
		a.closeWindow(strconv.Itoa(i), "w"+strconv.Itoa(i))
	}
	put("again")
	if len(a.items) != 1 {
		t.Errorf("ASSERTION: %d items are open, want the new one and no notice", len(a.items))
	}
}

// TestASourceThatFillsTheInboxWithQuestionsPaysForIt: questions that wait for
// an answer filled the Inbox, and the next one pushed out the only mail of
// another session. Two such sources must not do it together either, and
// questions of a small source stay while a crowd of finished turns is there.
func TestASourceThatFillsTheInboxWithQuestionsPaysForIt(t *testing.T) {
	for _, floods := range []int{1, 2, 5} {
		a := quietAttentionStore()
		put := func(kind, session, window string) {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.upsertLocked(AttentionItem{Kind: kind, Session: session, Window: window, Summary: "x"})
		}
		put(AttentionFinished, "work", "pane")
		for i := range attentionMaxItems + 200 {
			put(AttentionApproval, "flood"+strconv.Itoa(i%floods), strconv.Itoa(i))
		}
		put(AttentionFinished, "third", "pane")
		sessions := map[string]bool{}
		for _, it := range a.items {
			sessions[it.Session] = true
		}
		if !sessions["work"] || !sessions["third"] {
			t.Errorf("ASSERTION: %d sources of questions pushed out the item of another session (work %v, third %v)", floods, sessions["work"], sessions["third"])
		}
	}
	a := quietAttentionStore()
	put := func(kind, session, window string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.upsertLocked(AttentionItem{Kind: kind, Session: session, Window: window, Summary: "x"})
	}
	for i := range 3 {
		put(AttentionApproval, "work", "q"+strconv.Itoa(i))
	}
	for i := range attentionMaxItems + 200 {
		put(AttentionFinished, "s"+strconv.Itoa(i), "pane")
	}
	for i := range 3 {
		if !openKinds(a)[AttentionApproval+"/q"+strconv.Itoa(i)] {
			t.Errorf("ASSERTION: question %d of a small source left for a finished turn", i)
		}
	}
}

// TestTheFullInboxNoticeClosesWithTheItems: the notice stayed alone in an empty
// Inbox until a new item came. Each way that takes items away must close it.
func TestTheFullInboxNoticeClosesWithTheItems(t *testing.T) {
	ids := func(a *attentionStore) []string {
		a.mu.Lock()
		defer a.mu.Unlock()
		var out []string
		for _, id := range a.sortedIDsLocked() {
			if !attentionNotice(a.items[id]) {
				out = append(out, id)
			}
		}
		return out
	}
	for name, clear := range map[string]func(a *attentionStore){
		"dismiss": func(a *attentionStore) {
			for _, id := range ids(a) {
				a.dismiss(id)
			}
		},
		"snooze": func(a *attentionStore) {
			for _, id := range ids(a) {
				a.mu.Lock()
				_, verr := a.snoozeLocked(id, -1)
				a.mu.Unlock()
				if verr != nil {
					t.Fatal(verr)
				}
			}
		},
		"the sessions end": func(a *attentionStore) {
			a.closeSession("0")
			a.closeSession("1")
		},
	} {
		a := quietAttentionStore()
		for i := range attentionMaxItems + 2 {
			a.mu.Lock()
			a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: strconv.Itoa(i % 2), Window: strconv.Itoa(i), Summary: "x"})
			a.mu.Unlock()
		}
		if len(a.items) != attentionMaxItems+1 {
			t.Fatalf("setup: %d items, want a full Inbox and its notice", len(a.items))
		}
		clear(a)
		if len(a.items) != 0 {
			t.Errorf("ASSERTION: %s: %d items stay in the Inbox, want none", name, len(a.items))
		}
	}
}

// TestNoFloodOfApprovalsTakesTheRoomOfMail: mail that nobody read stays for any
// number of sources of approvals, and new mail comes in while they fill the
// Inbox.
func TestNoFloodOfApprovalsTakesTheRoomOfMail(t *testing.T) {
	put := func(a *attentionStore, it AttentionItem) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.upsertLocked(it)
	}
	mail := func(a *attentionStore, from string, thread uint64) {
		a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: from, FromLabel: from, Session: "work", ThreadID: thread, Text: "hello"})
	}
	for name, source := range map[string]func(i int) (session string, root *PaneRef){
		"one source": func(int) (string, *PaneRef) { return "flood", nil },
		"nine parents": func(i int) (string, *PaneRef) {
			return "flood", &PaneRef{Session: "flood", Window: "root" + strconv.Itoa(i%9)}
		},
		"eight sessions":         func(i int) (string, *PaneRef) { return "flood" + strconv.Itoa(i%8), nil },
		"sixty sessions":         func(i int) (string, *PaneRef) { return "flood" + strconv.Itoa(i%60), nil },
		"a source for each item": func(i int) (string, *PaneRef) { return "flood" + strconv.Itoa(i), nil },
	} {
		for _, kind := range []string{AttentionApproval, AttentionFinished} {
			a := quietAttentionStore()
			mail(a, "early", 1)
			for i := range attentionMaxItems + 300 {
				session, root := source(i)
				put(a, AttentionItem{Kind: kind, Session: session, Window: "w" + strconv.Itoa(i), Summary: "x", Root: root})
				if i%300 == 299 {
					put(a, AttentionItem{Kind: AttentionFinished, Session: session + "-done", Window: "d" + strconv.Itoa(i), Summary: "x"})
				}
			}
			mail(a, "late", 2)
			put(a, AttentionItem{Kind: AttentionApproval, Session: "trigger", Window: "last", Summary: "x"})
			for _, from := range []string{"early", "late"} {
				if !openKinds(a)[AttentionMail+"/"+from] {
					t.Errorf("ASSERTION: %s of %s: the %s mail is not in the Inbox", name, kind, from)
				}
			}
			if len(a.items) > attentionMaxItems+1 {
				t.Errorf("ASSERTION: %s of %s: the Inbox holds %d items", name, kind, len(a.items))
			}
		}
	}
}

// TestAWokenItemNeedsRoomToo: items that sleep come back to an Inbox that filled
// up meanwhile.
func TestAWokenItemNeedsRoomToo(t *testing.T) {
	now := time.Now()
	fill := func(a *attentionStore, session string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for i := range attentionMaxItems {
			a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: session + strconv.Itoa(i), Window: "w", Summary: "x"})
		}
	}
	sleepAll := func(a *attentionStore, until int64) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, id := range a.sortedIDsLocked() {
			if _, verr := a.snoozeLocked(id, until); verr != nil {
				t.Fatal(verr)
			}
		}
	}
	for name, wake := range map[string]func(a *attentionStore){
		"their time comes": func(a *attentionStore) {
			a.mu.Lock()
			defer a.mu.Unlock()
			now = now.Add(2 * time.Hour)
			a.wakeDueLocked()
		},
		"their panes ask again": func(a *attentionStore) {
			a.mu.Lock()
			defer a.mu.Unlock()
			for i := range attentionMaxItems {
				a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: "first" + strconv.Itoa(i), Window: "w", Summary: "y"})
			}
		},
		"the person undoes it": func(a *attentionStore) {
			for _, u := range append([]attentionUndo{}, a.undo...) {
				if _, verr := a.restore(u.item.ID); verr == nil {
					t.Error("ASSERTION: an item came back to a full Inbox")
				} else if !strings.Contains(verr.Message, "the Inbox is full") {
					t.Errorf("ASSERTION: the undo is refused with %q", verr.Message)
				}
			}
		},
	} {
		a := quietAttentionStore()
		a.now = func() time.Time { return now }
		fill(a, "first")
		sleepAll(a, now.Add(time.Hour).UnixNano())
		fill(a, "second")
		wake(a)
		a.mu.Lock()
		if n := len(a.items); n > attentionMaxItems+1 {
			t.Errorf("ASSERTION: %s: the Inbox holds %d items", name, n)
		}
		if n := len(a.snoozed); n != attentionMaxItems {
			t.Errorf("ASSERTION: %s: %d items sleep, want the %d that found no room", name, n, attentionMaxItems)
		}
		if a.wakeTimer != nil {
			a.wakeTimer.Stop()
		}
		a.mu.Unlock()
	}
}

// TestTheFullInboxNoticeClosesWhenThereIsRoom: the notice stayed while hundreds
// of places were free.
func TestTheFullInboxNoticeClosesWhenThereIsRoom(t *testing.T) {
	a := quietAttentionStore()
	for i := range attentionMaxItems + 2 {
		a.mu.Lock()
		a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: strconv.Itoa(i), Window: "w", Summary: "x"})
		a.mu.Unlock()
	}
	notice := func() bool { return openKinds(a)[AttentionErrored+"/"] }
	if !notice() {
		t.Fatal("setup: a full Inbox has no notice")
	}
	a.dismiss(a.byKey[attentionKey(AttentionQuestion, "0", "w", 0)])
	if !notice() {
		t.Error("ASSERTION: the notice closed with one free place, so it comes and goes with each item")
	}
	for i := 1; i <= attentionCrowd; i++ {
		a.dismiss(a.byKey[attentionKey(AttentionQuestion, strconv.Itoa(i), "w", 0)])
	}
	if notice() {
		t.Errorf("ASSERTION: the notice is open with %d of %d items", len(a.items), attentionMaxItems)
	}
}

// TestMarkUnreadInAFullInbox: the pane has no item then, and the daemon must
// say so.
func TestMarkUnreadInAFullInbox(t *testing.T) {
	a := quietAttentionStore()
	for i := range attentionMaxItems {
		a.mu.Lock()
		a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: strconv.Itoa(i), Window: "w", Summary: "x"})
		a.mu.Unlock()
	}
	if it, ok := a.openUnread(AttentionItem{Session: "work", Window: "done", Count: 1}); ok {
		t.Errorf("ASSERTION: a finished turn took the room of a question: %+v", it)
	}
}
