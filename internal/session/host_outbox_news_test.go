package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestNewsRetryMembership(t *testing.T) {
	for _, tc := range []struct {
		name              string
		openFirst, stored bool
	}{
		{"reopens after lost reply", false, true},
		{"reopens after failed send", false, false},
		{"closes after lost reply", true, true},
		{"closes after failed send", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkNewsMembership(t, tc.openFirst, tc.stored, false)
		})
	}
}

func TestNewsFirstSaveBeforeOpen(t *testing.T) {
	checkNewsMembership(t, true, false, true)
}

func checkNewsMembership(t *testing.T, openFirst, stored, failFirstSave bool) {
	t.Helper()
	d, far, _ := startHubAndGatedFar(t)
	waitForHostUp(t, d, "build")
	leads, lead, _ := twoWindowSession(t, far.daemon, "leads")
	s, a, b := twoWindowSession(t, d, "workers")
	link := &LinkLead{Machine: "build", Session: leads.Name(), Window: lead}
	if err := s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			st.Windows[i].LinkLead = link
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o := d.outbox
	if !o.pause() {
		t.Fatal("Cannot pause the outbox.")
	}
	agentInPane(t, d, s, a, "claude", "sleep 600\n")
	newsState(t, s, a, AgentStateWorking, "")
	newsState(t, s, a, AgentStateDone, "final-alpha")
	newsState(t, s, b, AgentStateWorking, "")
	newsState(t, s, b, AgentStateLimitReached, "resets 9am")
	d.flushAgentEnds()

	transcript := func(open bool) {
		t.Helper()
		answer := "final-alpha"
		if open {
			answer = ""
		}
		joinRecord(t, s, a, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "q", "Check this", answer))
		w, _ := findWindowState(s.GetState(), a)
		if d.turnOpen(s, w) != open {
			t.Fatal("Unexpected transcript state.")
		}
	}
	reload := func() {
		t.Helper()
		o.file.wait()
		next := newHostOutbox(d)
		t.Cleanup(next.stopUploads)
		next.load(o.path)
		o = next
	}
	entry := func() outboxEntry {
		t.Helper()
		o.mu.Lock()
		defer o.mu.Unlock()
		e, _ := o.nextLocked("build")
		if e == nil || len(o.entries) != 1 {
			t.Fatalf("Expected one ready entry. Got %d entries.", len(o.entries))
		}
		return *e
	}
	delivery := func(raw json.RawMessage) string {
		t.Helper()
		var p sendAgentMessageParams
		if json.Unmarshal(raw, &p) != nil || p.DeliveryID == "" {
			t.Fatal("Missing delivery ID.")
		}
		return p.DeliveryID
	}
	mail := func() []AgentMessage { return far.daemon.agents.unreadFor(leads.ID, lead) }
	lose := func(store, finish, limit bool) string {
		t.Helper()
		e := entry()
		id := delivery(e.Params)
		var attempted bool
		o.mu.Lock()
		o.failCall = func(raw json.RawMessage) error {
			attempted = true
			if delivery(raw) != id || strings.Contains(string(raw), "final-alpha") != finish || strings.Contains(string(raw), "9am") != limit {
				t.Fatalf("Unexpected delivery %s", raw)
			}
			if store {
				if _, err := d.federation.Call(d.ctx, e.Host, "send-agent-message", raw); err != nil {
					t.Fatal(err)
				}
			}
			return errors.New("link down")
		}
		o.mu.Unlock()
		if _, err := o.sendNow(e); err == nil || !attempted {
			t.Fatalf("Expected a failed attempt. Got %v.", err)
		}
		reload()
		if delivery(entry().Params) != id {
			t.Fatal("Reload changed the delivery ID.")
		}
		return id
	}
	ack := func(failSave bool) {
		t.Helper()
		e := entry()
		if _, err := o.sendNow(e); err != nil {
			t.Fatal(err)
		}
		if failSave {
			o.file.mu.Lock()
			o.file.write = func(string, []byte) error { return errors.New("disk full") }
			o.file.mu.Unlock()
		}
		if !o.remove(e.ID, nil) {
			t.Fatal("Missing acknowledged entry.")
		}
		reload()
	}

	if failFirstSave {
		transcript(false)
		o.file.wait()
		o.file.mu.Lock()
		o.file.write = func(string, []byte) error { return errors.New("disk full") }
		o.file.mu.Unlock()
		called := false
		o.failCall = func(json.RawMessage) error {
			called = true
			return errors.New("unexpected send")
		}
		_, err := o.sendNow(entry())
		o.file.wait()
		o.file.mu.Lock()
		o.file.write = nil
		o.file.mu.Unlock()
		if called || err == nil {
			t.Fatal("The first call must wait for a successful save.")
		}
	}
	transcript(openFirst)
	id := lose(stored, !openFirst, true)
	if got := mail(); stored && (len(got) != 1 || got[0].DeliveryID != id) || !stored && len(got) != 0 {
		t.Fatalf("Unexpected mail after first attempt %v", got)
	}
	transcript(!openFirst)
	if !openFirst {
		called := false
		o.failCall = func(json.RawMessage) error {
			called = true
			return errors.New("unexpected retry")
		}
		o.flush("build")
		o.mu.Lock()
		waiting := len(o.entries) == 1 && !o.entries[0].retryAt.IsZero() && o.retry["build"] != nil
		if timer := o.retry["build"]; timer != nil {
			timer.Stop()
		}
		o.paused = true
		o.mu.Unlock()
		if called || !waiting {
			t.Fatal("The reopened finish must wait in the outbox without sending a smaller batch.")
		}
		reload()
		transcript(false)
	}
	if lose(true, !openFirst, true) != id {
		t.Fatal("The retry changed the delivery ID.")
	}
	if openFirst && stored {
		ack(true)
		if delivery(entry().Params) != id {
			t.Fatal("The failed removal must leave the original delivery on disk.")
		}
	}
	ack(false)
	if openFirst {
		if len(d.ends.waiting()) != 0 || o.count("build") != 1 {
			t.Fatal("The deferred finish must survive removal and reload in the outbox.")
		}
		if lose(true, true, false) == id {
			t.Fatal("The deferred finish reused the first delivery ID.")
		}
		ack(false)
	}
	var text strings.Builder
	for _, m := range mail() {
		text.WriteString(m.Text)
	}
	if strings.Count(text.String(), "final-alpha") != 1 || strings.Count(text.String(), "9am") != 1 || o.count("build") != 0 || len(d.ends.waiting()) != 0 {
		t.Fatalf("Expected one finish, one limit and no pending notices. Got %s", text.String())
	}
}

func TestNewsSaveBeforeFirstCall(t *testing.T) {
	d, _, _ := startHubAndGatedFar(t)
	waitForHostUp(t, d, "build")
	o := d.outbox
	if !o.pause() {
		t.Fatal("Cannot pause the outbox.")
	}
	called := false
	o.mu.Lock()
	o.failCall = func(json.RawMessage) error {
		called = true
		return errors.New("link down")
	}
	o.mu.Unlock()
	relay := &newsRelay{Facts: []newsFact{{Window: "worker", Session: "workers", Name: "worker", State: AgentStateNone, Ended: "it left the pane"}}}
	params := mustJSON(map[string]string{"session": "leads", "to": "lead", "from": taskByDaemon, "text": "notice"})
	if _, err := d.sendAgentMessageToHost(nil, "build", "leads", "lead", taskByDaemon, params, relay); err != nil {
		t.Fatal(err)
	}
	if called || o.count("build") != 1 {
		t.Fatal("An idle link must queue news before its first call.")
	}
	o.mu.Lock()
	e := o.entries[0]
	o.mu.Unlock()
	o.file.mu.Lock()
	o.file.write = func(string, []byte) error { return errors.New("disk full") }
	o.file.mu.Unlock()
	_, err := o.sendNow(e)
	o.file.mu.Lock()
	o.file.write = nil
	o.file.mu.Unlock()
	if err == nil || called || o.count("build") != 1 {
		t.Fatal("A failed save must keep the entry and block the call.")
	}
	if _, err := o.sendNow(e); err == nil || !called {
		t.Fatal("The next successful save must allow a call.")
	}
}
