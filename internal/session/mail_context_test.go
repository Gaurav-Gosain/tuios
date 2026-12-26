package session

import (
	"strings"
	"testing"
	"time"
)

func TestShortMailInOwnHook(t *testing.T) {
	d, sp, reader, _, _ := mailFixture(t, "read")
	s := d.manager.GetSession("a")
	d.mailWake.grace = time.Hour
	d.SetMailWake(true)
	c := dialVerb(t, sp)
	send := func(text string) {
		m := mustMail(t, d.agents, s.ID, AgentMessage{Kind: agentMsgDirect, To: reader, Text: text})
		d.noteMailSent(s.ID, reader, m.ID, queueOrigin{kind: queueByShell})
	}
	send("first line\nsecond line")
	p := map[string]any{"session": "a", "window": reader, "lease": true, "inline": true, "harness": "claude-code"}
	r := result(t, callP(c, t, "agent-mail-notice", p))
	got := r["notice"].(string)
	if !strings.Contains(got, "begin untrusted content") || !strings.Contains(got, "│ second line") || strings.Contains(got, "read-agent-messages") {
		t.Fatalf("hook notice = %q", got)
	}
	if len(d.agents.unreadFor(s.ID, reader)) != 1 {
		t.Fatal("mail was read before delivery")
	}
	send("later")
	result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "a", "window": reader, "commit": r["lease"]}))
	if left := d.agents.unreadFor(s.ID, reader); len(left) != 1 || left[0].Text != "later" {
		t.Fatalf("wrong mail left: %+v", left)
	}
}

func TestHookMailRequiresReadAccess(t *testing.T) {
	d, sp, reader, _, _ := mailFixture(t, "write")
	s := d.manager.GetSession("a")
	d.mailWake.grace = time.Hour
	d.SetMailWake(true)
	m := mustMail(t, d.agents, s.ID, AgentMessage{Kind: agentMsgDirect, To: reader, Text: "keep this private"})
	d.noteMailSent(s.ID, reader, m.ID, queueOrigin{kind: queueByShell})
	r := result(t, callP(dialVerb(t, sp), t, "agent-mail-notice", map[string]any{"session": "a", "window": reader, "lease": true, "inline": true, "harness": "claude-code"}))
	if got := r["notice"].(string); strings.Contains(got, "private") || !strings.Contains(got, "read-agent-messages") {
		t.Errorf("notice without read access = %q", got)
	}
}

func TestLegacyMailNoticeStaysCountOnly(t *testing.T) {
	d, sp, reader, _, _ := mailFixture(t, "read")
	s := d.manager.GetSession("a")
	d.mailWake.grace = time.Hour
	d.SetMailWake(true)
	m := mustMail(t, d.agents, s.ID, AgentMessage{
		Kind: agentMsgDirect, To: reader, Subject: "subject-marker", Text: "body-marker",
	})
	d.noteMailSent(s.ID, reader, m.ID, queueOrigin{kind: queueByShell})
	c := dialVerb(t, sp)
	r := result(t, callP(c, t, "agent-mail-notice", map[string]any{
		"session": "a", "window": reader, "lease": true, "harness": "claude-code",
	}))
	got := r["notice"].(string)
	if strings.Contains(got, "subject-marker") || strings.Contains(got, "body-marker") || !strings.Contains(got, "read-agent-messages") {
		t.Error("legacy hook received the wrong notice")
	}
	ack := result(t, callP(c, t, "agent-mail-notice", map[string]any{
		"session": "a", "window": reader, "commit": r["lease"],
	}))
	if ack["committed"] != true || len(d.agents.unreadFor(s.ID, reader)) != 1 {
		t.Fatal("legacy hook must acknowledge the notice and leave the message unread")
	}
}

func TestHookMailLeaseAcrossUpgrade(t *testing.T) {
	b := busWith("s")
	b.leaseSeq = 3
	for i := 1; i <= 5; i++ {
		mustMail(t, b, "s", AgentMessage{Kind: agentMsgDirect, To: "pane", Text: "sample"})
	}
	b.noticed = map[string]noticeMark{
		"pane": {id: 2, sid: "s", lease: 3, leaseTo: 5, leaseUntil: time.Now().Add(time.Minute), whole: []uint64{3, 5}},
	}
	var mail handoffMail
	roundTripJSON(t, b.handoffState(), &mail)
	next := newAgentBus()
	next.restore(mail, nil)
	ids, _, ok := next.commitNoticeRead("pane", 3)
	if !ok || len(ids) != 2 || ids[0] != 3 || ids[1] != 5 {
		t.Fatalf("commit after upgrade returned %v, %v", ids, ok)
	}
	if _, _, ok := next.commitNoticeRead("pane", 3); ok {
		t.Fatal("the same lease committed twice")
	}
}

func TestHookMailDoesNotRepeatActiveDelivery(t *testing.T) {
	d, sp, reader, _, _ := mailFixture(t, "read")
	s := d.manager.GetSession("a")
	d.mailWake.grace = time.Hour
	d.SetMailWake(true)
	send := func(text string) {
		m := mustMail(t, d.agents, s.ID, AgentMessage{Kind: agentMsgDirect, To: reader, Text: text})
		d.noteMailSent(s.ID, reader, m.ID, queueOrigin{kind: queueByShell})
	}
	c := dialVerb(t, sp)
	p := map[string]any{"session": "a", "window": reader, "lease": true, "inline": true, "harness": "claude-code"}
	send("first-marker")
	a := result(t, callP(c, t, "agent-mail-notice", p))
	if !strings.Contains(a["notice"].(string), "first-marker") {
		t.Fatal("first hook did not receive the message")
	}
	send("later-marker")
	b := result(t, callP(dialVerb(t, sp), t, "agent-mail-notice", p))
	if strings.Contains(b["notice"].(string), "first-marker") {
		t.Error("second hook repeated the active delivery")
	}
	ack := result(t, callP(c, t, "agent-mail-notice", map[string]any{
		"session": "a", "window": reader, "commit": a["lease"],
	}))
	left := d.agents.unreadFor(s.ID, reader)
	if ack["committed"] != true || len(left) != 1 || left[0].Text != "later-marker" {
		t.Fatal("the first commit must leave only the later message unread")
	}
}
func TestHookMailCommitPublishesReadState(t *testing.T) {
	d, _, reader, _, _ := mailFixture(t, "read")
	sid := d.manager.GetSession("a").ID
	b := d.agents
	a := mustMail(t, b, sid, AgentMessage{Kind: agentMsgDirect, To: reader, Text: "first"})
	_, fresh, token := b.takeNotice(sid, reader, false, true)
	if !fresh || token == 0 {
		t.Fatal("missing initial lease")
	}
	b.mu.Lock()
	m := b.noticed[reader]
	m.whole = []uint64{a.ID}
	b.noticed[reader] = m
	b.mu.Unlock()
	later := mustMail(t, b, sid, AgentMessage{Kind: agentMsgDirect, To: reader, Text: "later"})
	if _, _, ok := b.commitNoticeRead(reader, token); !ok {
		t.Fatal("commit failed")
	}
	sum, fresh, _ := b.takeNotice(sid, reader, false, true)
	if !fresh || sum.unread != 1 || sum.newest != later.ID {
		t.Fatalf("next hook sees %d unread, newest %d, fresh %v", sum.unread, sum.newest, fresh)
	}
}
