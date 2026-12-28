package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestNewsWhenWorkerWritesToLead(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, lead, worker := twoWindowSession(t, d, "crew")
	ref := PaneRef{Session: s.Name(), Window: lead}
	s.setAgentParent(worker, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	c := &connState{}
	c.paneBound.Store(&worker)
	mail := func() {
		t.Helper()
		if _, err := d.sendAgentMessage(c, sendAgentMessageParams{Session: s.Name(), From: worker, To: lead, Text: "result"}, true); err != nil {
			t.Fatal(err)
		}
	}
	inbox := &endedCrew{t: t, d: d, c: dialVerb(t, sp), sess: s, lead: lead}
	check := func(n int, want string) {
		t.Helper()
		d.flushAgentEnds()
		if msgs := inbox.mail(); len(msgs) != n || !strings.Contains(msgs[n-1].Text, want) {
			t.Fatalf("want %d messages ending with %q, got %+v", n, want, msgs)
		}
	}
	newsState(t, s, worker, AgentStateWorking, "")
	mail()
	newsState(t, s, worker, AgentStateWorking, "finishing")
	newsState(t, s, worker, AgentStateDone, "already mailed")
	check(1, "result")
	newsState(t, s, worker, AgentStateWorking, "")
	newsState(t, s, worker, AgentStateIdle, "")
	check(2, "finished its turn")
	newsState(t, s, worker, AgentStateWorking, "")
	mail()
	newsState(t, s, worker, AgentStateErrored, "failed")
	check(4, "stopped on an error")
}

func TestNewsAfterMailAcrossLink(t *testing.T) {
	d, far, _ := startHubAndGatedFar(t)
	waitForHostUp(t, d, "build")
	leads, lead, other := twoWindowSession(t, far.daemon, "leads")
	s := makeSessionWithWindow(t, d, "workers")
	id := s.GetState().Windows[0].ID
	if err := s.mutateState(func(st *SessionState) error {
		st.Windows[0].LinkLead = &LinkLead{Machine: "build", Session: leads.Name(), Window: lead}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c := &connState{}
	c.paneBound.Store(&id)
	workerMail := func(to string) {
		t.Helper()
		params := map[string]string{"host": "build", "session": leads.Name(), "from": id, "to": to, "text": "result"}
		if _, err := d.verbSendAgentMessage(c, mustJSON(params)); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(to string, want bool) {
		t.Helper()
		newsState(t, s, id, AgentStateWorking, "")
		workerMail(to)
		newsState(t, s, id, AgentStateDone, "my answer")
		l := newsLead{host: "build", ref: PaneRef{Session: leads.Name(), Window: lead}}
		_, _, _, ok := d.newsLineOf(l, childNews{window: id, finished: true})
		if ok != want {
			t.Fatalf("mail to %s: finish notice = %v, want %v", to, ok, want)
		}
	}
	finish(other, true)
	finish(shortWindowID(lead), false)
}

func TestNewsIgnoresOldOrUnprovenReports(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, lead, id := twoWindowSession(t, d, "crew")
	l := newsLead{ref: PaneRef{Session: s.Name(), Window: lead}}
	s.setAgentParent(id, &agentParent{ref: l.ref, link: AgentLink{Root: l.ref, Depth: 1}})
	c := &connState{}
	c.paneBound.Store(&id)
	p := sendAgentMessageParams{To: lead, From: id, Session: s.Name(), Text: "result"}
	newsState(t, s, id, AgentStateWorking, "")
	old := d.workerMail(c, p)
	if old == nil {
		t.Fatal("no receipt for a worker")
	}
	newsState(t, s, id, AgentStateDone, "first")
	newsState(t, s, id, AgentStateWorking, "")
	old(lead)
	if _, err := d.sendAgentMessage(nil, p, true); err != nil {
		t.Fatal(err)
	}
	p.ReplyTo = 100
	if _, err := d.sendAgentMessage(c, p, true); err == nil {
		t.Fatal("the invalid reply went through")
	}
	newsState(t, s, id, AgentStateDone, "second")
	if _, _, _, ok := d.newsLineOf(l, childNews{window: id, finished: true}); !ok {
		t.Fatal("a late, unproven or failed send hid another finish")
	}
}

func TestNewsWaitsForQueuedResult(t *testing.T) {
	d, far, _ := startHubAndGatedFar(t)
	waitForHostUp(t, d, "build")
	leads, _, lead := twoWindowSession(t, far.daemon, "leads")
	s := makeSessionWithWindow(t, d, "workers")
	id := s.GetState().Windows[0].ID
	l := newsLead{host: "build", ref: PaneRef{Session: leads.Name(), Window: lead}}
	if err := s.mutateState(func(st *SessionState) error {
		st.Windows[0].LinkLead = &LinkLead{Machine: l.host, Session: l.ref.Session, Window: lead}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c := &connState{}
	c.paneBound.Store(&id)
	if !d.outbox.pause() {
		t.Fatal("cannot pause outbox")
	}
	if _, _, err := d.outbox.enqueue(outboxEntry{Host: l.host, Params: mustJSON(map[string]string{"text": "earlier"})}); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		_, _, _, ok := d.newsLineOf(l, childNews{window: id, finished: true})
		if ok != want {
			t.Errorf("finish news = %v, want %v", ok, want)
		}
	}
	send := func(to string) outboxEntry {
		t.Helper()
		newsState(t, s, id, AgentStateWorking, "")
		params := map[string]string{"session": l.ref.Session, "host": l.host, "to": to, "from": id, "text": "result"}
		if _, err := d.verbSendAgentMessage(c, mustJSON(params)); err != nil {
			t.Fatal(err)
		}
		newsState(t, s, id, AgentStateDone, "done")
		d.outbox.mu.Lock()
		defer d.outbox.mu.Unlock()
		return d.outbox.entries[len(d.outbox.entries)-1]
	}
	e := send(lead)
	check(true)
	d.outbox.mu.Lock()
	d.outbox.failCall = func(json.RawMessage) error { return errors.New("refused") }
	d.outbox.mu.Unlock()
	if _, err := d.outbox.sendNow(e); err == nil {
		t.Fatal("expected refusal")
	}
	check(true)
	d.outbox.mu.Lock()
	d.outbox.failCall = nil
	d.outbox.mu.Unlock()
	e = send("Second")
	check(true)
	if _, err := d.outbox.call(e.Host, e.Pane, e.Params); err != nil {
		t.Fatal(err)
	}
	if _, err := d.outbox.sendNow(e); err != nil {
		t.Fatal(err)
	}
	check(false)

	old := send(lead)
	newsState(t, s, id, AgentStateWorking, "")
	newsState(t, s, id, AgentStateDone, "another answer")
	restoreNewsTable(t, d)
	if _, err := d.outbox.sendNow(old); err != nil {
		t.Fatal(err)
	}
	check(true)
}
