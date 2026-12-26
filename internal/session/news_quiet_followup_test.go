package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestNewsQuietLegacyReset(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	if !d.outbox.pause() {
		t.Fatal("cannot pause the outbox")
	}
	_, root := pendingHandoffNews(t, d, true)
	if !d.prepareSavedState() {
		t.Fatal("cannot prepare the saved notices")
	}
	entries := savedNewsEntries(t, d.outbox)
	if len(entries) != 1 || entries[0].To != root {
		t.Fatalf("expected one batch for the root, got %d entries", len(entries))
	}
	checkUrgentNews(t, newsParams(t, entries[0].Params).Text)
	if !d.outbox.legacyNewsReady() {
		t.Fatal("a complete batch with a reset time blocked the older reader")
	}
}

func TestNewsQuietChangedResetAfterLostReply(t *testing.T) {
	d, far, _ := startHubAndGatedFar(t)
	waitForHostUp(t, d, "build")
	leads, lead, _ := twoWindowSession(t, far.daemon, "leads")
	s, _, id := twoWindowSession(t, d, "workers")
	if err := s.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, id)
		if err != nil {
			return err
		}
		st.Windows[i].LinkLead = &LinkLead{Machine: "build", Session: leads.Name(), Window: lead}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o := d.outbox
	if !o.pause() {
		t.Fatal("cannot pause the outbox")
	}
	inbox := func() string {
		var text strings.Builder
		for _, m := range far.daemon.agents.unreadFor(leads.ID, lead) {
			text.WriteString(m.Text)
		}
		return text.String()
	}
	newsState(t, s, id, AgentStateWorking, "")
	newsState(t, s, id, AgentStateLimitReached, "resets 9am")
	d.flushAgentEnds()
	entries := newsOrderEntries(o)
	if len(entries) != 1 {
		t.Fatalf("got %d batches, want one", len(entries))
	}
	e := entries[0]
	lost := errors.New("lost reply")
	o.mu.Lock()
	o.failCall = func(raw json.RawMessage) error {
		if _, err := d.federation.Call(d.ctx, e.Host, "send-agent-message", raw); err != nil {
			return err
		}
		return lost
	}
	o.mu.Unlock()
	_, err := o.sendNow(e)
	o.mu.Lock()
	o.failCall = nil
	o.mu.Unlock()
	if !errors.Is(err, lost) || strings.Count(inbox(), "9am") != 1 {
		t.Fatalf("first delivery: %v, inbox %q", err, inbox())
	}
	newsState(t, s, id, AgentStateLimitReached, "resets 11am")
	if _, err := o.sendNow(e); err != nil {
		t.Fatal(err)
	}
	o.remove(e.ID, nil)
	newsState(t, s, id, AgentStateWorking, "")
	newsState(t, s, id, AgentStateLimitReached, "resets 11am")
	d.flushAgentEnds()
	for _, queued := range newsOrderEntries(o) {
		if _, err := o.sendNow(queued); err != nil {
			t.Fatal(err)
		}
		o.remove(queued.ID, nil)
	}
	if got := inbox(); strings.Count(got, "9am") != 1 || strings.Count(got, "11am") != 1 {
		t.Fatalf("want one warning for each reset, got %q", got)
	}
}

func TestNewsQuietLocalFailureAfterDeparture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		var delivered int
		table.tell = func(l newsLead, alarm uint64) {
			b, _ := table.take(l.key(), alarm)
			if b != nil && b.newsAt("worker") >= 0 {
				delivered++
			}
		}
		table.add(lead, time.Now(), nil, childNews{window: "worker", at: time.Now().UnixNano(), gone: goneLeft})
		time.Sleep(time.Second)
		table.add(lead, time.Now(), nil, childNews{window: "worker", at: time.Now().UnixNano()})
		time.Sleep(newsGather + time.Millisecond)
		synctest.Wait()
		if delivered != 1 {
			t.Errorf("the old departure held the new failure past the urgent deadline")
		}
		time.Sleep(newsLongest)
		synctest.Wait()
		if delivered != 1 {
			t.Errorf("got %d deliveries, want one", delivered)
		}
	})
}
