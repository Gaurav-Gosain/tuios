package session

import (
	"strconv"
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
