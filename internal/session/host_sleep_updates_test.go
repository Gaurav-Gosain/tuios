package session

import (
	"testing"
	"time"
)

func TestSnoozedLinkedMailTracksRenameAndPeek(t *testing.T) {
	src, events := recordingAttention()
	hub, _, clock := lifecycleStore(t)
	msg := AgentMessage{Kind: agentMsgDirect, Session: "work", From: "a", To: AgentInboxHuman, ThreadID: 4, Text: "Ready", SentAt: time.Now().UnixNano()}
	src.noteMail(msg)
	hub.hostReplace("build", openItems(t, src))
	id := openItems(t, hub)[0].ID
	until := clock.now().Add(time.Minute).UnixNano()
	if e := snooze(t, hub, id, until); e != nil {
		t.Fatal(e)
	}
	hub.setHostMuted("build", true)
	n := len(*events)
	relay := func() {
		for _, ev := range (*events)[n:] {
			hub.hostApply("build", ev.Action, *ev.Attention)
		}
		n = len(*events)
	}
	src.renameSession("work", "renamed")
	src.noteMailSeen("renamed", 4, 1)
	relay()
	rows, _, _ := hub.list(attentionQuery{snoozed: true})
	if len(rows) != 1 || rows[0].Session != "renamed" || rows[0].Seen != 1 || rows[0].SnoozedUntil != until {
		t.Error("The sleeping row lost the new session or seen count")
	}
	hub.setHostMuted("build", false)
	if len(openItems(t, hub)) != 0 {
		t.Error("A rename and peek woke mail before the deadline")
	}
	msg.Session, msg.Text = "renamed", "New message"
	src.noteMail(msg)
	relay()
	if rows := openItems(t, hub); len(rows) != 1 || rows[0].Count != 2 || rows[0].Seen != 1 {
		t.Fatal("New mail did not wake the thread")
	}
}
