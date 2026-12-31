package session

import (
	"strconv"
	"strings"
	"testing"
)

// TestMailAtItsLimitKeepsTheMailOfOthers: with mail at, just under and just
// over the room that new mail always finds, a flood of mail pays for the mail of
// another session. It never pushes out mail that nobody read.
func TestMailAtItsLimitKeepsTheMailOfOthers(t *testing.T) {
	mail := func(a *attentionStore, session, from string, thread int) {
		a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: from, FromLabel: from, Session: session, ThreadID: uint64(thread), Text: "hello"})
	}
	sources := map[string]func(i int) string{
		"one flood session":        func(int) string { return "flood" },
		"a flood of many sessions": func(i int) string { return "flood" + strconv.Itoa(i) },
	}
	for name, flood := range sources {
		for _, floodMail := range []int{attentionCrowd - 2, attentionCrowd - 1, attentionCrowd, attentionCrowd + 1} {
			for _, roots := range []int{1, 9, attentionMaxItems} {
				where := name + ", " + strconv.Itoa(floodMail) + " mails, " + strconv.Itoa(roots) + " roots"
				a := quietAttentionStore()
				mail(a, "work", "early", 1)
				for i := range floodMail {
					mail(a, flood(i), "f"+strconv.Itoa(i), 1000+i)
				}
				approval := func(i int) {
					a.mu.Lock()
					defer a.mu.Unlock()
					root := &PaneRef{Session: "flood", Window: "root" + strconv.Itoa(i%roots)}
					a.upsertLocked(AttentionItem{Kind: AttentionApproval, Session: "flood", Window: "w" + strconv.Itoa(i), Summary: "x", Root: root})
				}
				for i := 0; len(a.items) < attentionMaxItems; i++ {
					approval(i)
				}
				want := []string{"early"}
				if name == "one flood session" {
					mail(a, "work", "late", 2)
					want = append(want, "late")
				}
				for i := range 300 {
					mail(a, flood(5000+i), "g"+strconv.Itoa(i), 5000+i)
					approval(5000 + i)
				}
				for _, from := range want {
					if !openKinds(a)[AttentionMail+"/"+from] {
						t.Errorf("ASSERTION: %s: the %s mail is not in the Inbox", where, from)
					}
				}
			}
		}
	}
}

// TestAFloodOfMailFromManySessionsStopsAtItsLimit: when no sender has more mail
// than another, the newest mail waits outside and no mail in the Inbox goes.
func TestAFloodOfMailFromManySessionsStopsAtItsLimit(t *testing.T) {
	a := quietAttentionStore()
	put := func(session string, thread int) {
		a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: session, FromLabel: session, Session: session, ThreadID: uint64(thread), Text: "hello"})
	}
	for i := range attentionCrowd - 1 {
		put("flood"+strconv.Itoa(i), i)
	}
	put("work", 900)
	for i := 0; len(a.items) < attentionMaxItems; i++ {
		a.mu.Lock()
		a.upsertLocked(AttentionItem{Kind: AttentionApproval, Session: "s" + strconv.Itoa(i), Window: "w" + strconv.Itoa(i), Summary: "x"})
		a.mu.Unlock()
	}
	for i := range 300 {
		put("more"+strconv.Itoa(i), 1000+i)
	}
	if !openKinds(a)[AttentionMail+"/work"] {
		t.Error("ASSERTION: a flood of mail pushed out mail that nobody read")
	}
}

// TestASessionKeepsItsOnlyMail: the approvals of a session do not count as
// mail. A session with one mail and more approvals than others keeps its mail,
// and mail from any number of sessions leaves room for an approval.
func TestASessionKeepsItsOnlyMail(t *testing.T) {
	mail := func(a *attentionStore, session, from string, thread int) {
		a.noteMail(AgentMessage{Kind: agentMsgDirect, To: AgentInboxHuman, From: from, FromLabel: from, Session: session, ThreadID: uint64(thread), Text: "hello"})
	}
	approval := func(a *attentionStore, session, window string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.upsertLocked(AttentionItem{Kind: AttentionApproval, Session: session, Window: window, Summary: "x"})
	}
	for _, others := range []int{attentionCrowd - 1, attentionCrowd, attentionMaxItems / 2, attentionMaxItems} {
		where := strconv.Itoa(others) + " other mails"
		a := quietAttentionStore()
		mail(a, "work", "work", 1)
		approval(a, "work", "one")
		approval(a, "work", "two")
		for i := range others {
			mail(a, "one"+strconv.Itoa(i), "one"+strconv.Itoa(i), 1000+i)
		}
		for i := 0; len(a.items) < attentionMaxItems; i++ {
			approval(a, "s"+strconv.Itoa(i), "w"+strconv.Itoa(i))
		}
		held := openKinds(a)
		mail(a, "work", "work again", 2)
		for i := range 50 {
			mail(a, "new"+strconv.Itoa(i), "new"+strconv.Itoa(i), 9000+i)
		}
		approval(a, "late", "late")
		now := openKinds(a)
		for key := range held {
			if strings.HasPrefix(key, AttentionMail+"/") && !now[key] {
				t.Errorf("ASSERTION: %s: the only mail of a session is gone: %s", where, key)
			}
		}
		if others >= attentionMaxItems/2 && !now[AttentionApproval+"/late"] {
			t.Errorf("ASSERTION: %s: mail left no room for an approval", where)
		}
	}
}

func TestNewMailWakesSnoozedThreadWithSameSubject(t *testing.T) {
	for _, subject := range []string{"Build", "Build failed"} {
		a, _, _ := lifecycleStore(t)
		msg := AgentMessage{Kind: agentMsgDirect, ID: 4, ThreadID: 4, Session: "work", From: "w1", To: AgentInboxHuman, Subject: "Build", Text: "Started"}
		a.noteMail(msg)
		first := openItems(t, a)[0]
		if err := snooze(t, a, first.ID, SnoozeUntilChange); err != nil {
			t.Fatal(err)
		}
		msg.ID, msg.ReplyTo, msg.Subject, msg.Text = 5, 4, subject, "Failed"
		a.noteMail(msg)
		items := openItems(t, a)
		if len(items) != 1 || items[0].ID != first.ID || items[0].Count != 2 || items[0].Summary != subject {
			t.Errorf("Expected both messages in the open thread. Got %v", items)
		}
	}
}
