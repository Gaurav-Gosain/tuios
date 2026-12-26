package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

type newsOrderFixture struct {
	hub     *Daemon
	workers *Session
	o       *hostOutbox
	mail    func() []AgentMessage
}

func queueOrderedNews(t *testing.T, failures int, finish, reload bool) newsOrderFixture {
	t.Helper()
	d, far, down := startHubAndGatedFar(t)
	waitForHostUp(t, d, "build")
	leads, lead, _ := twoWindowSession(t, far.daemon, "leads")
	link := &LinkLead{Machine: "build", Session: leads.Name(), Window: lead}
	o := d.outbox
	if !o.pause() {
		t.Fatal("cannot pause the outbox")
	}
	if reload {
		down.Store(true)
		far.breakLink()
		waitForHostDown(t, d, "build")
	}
	s := makeSessionWithWindow(t, d, "workers")
	if err := s.mutateState(func(st *SessionState) error {
		add := func(id string) {
			st.Windows = append(st.Windows, WindowState{ID: id, Workspace: 1, CustomName: "worker", LinkLead: link,
				AgentHarness: "claude-code", AgentState: AgentStateWorking, AgentStateAt: time.Now().UnixNano()})
		}
		if finish {
			add(newsWorkerID(failures))
		}
		for i := range failures {
			add(newsWorkerID(i))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.mutateState(func(st *SessionState) error {
		for i := range st.Windows[1:] {
			w := &st.Windows[i+1]
			w.AgentStateAt = time.Now().UnixNano()
			switch {
			case finish && i == 0:
				w.AgentState, w.AgentMessage = AgentStateDone, "routine-result"
			case finish:
				w.AgentState, w.AgentMessage = AgentStateErrored, newsFailure(i-1, false)
			default:
				w.AgentState, w.AgentMessage = AgentStateErrored, newsFailure(i, false)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.ends.mu.Lock()
	b := d.ends.leads["build/"+lead]
	if b == nil || b.alarm == 0 || len(b.news) == 0 || finish && !b.news[0].finished {
		d.ends.mu.Unlock()
		t.Fatal("expected pending news with the routine finish first when present")
	}
	b.stop()
	target, alarm := b.lead, b.alarm
	d.ends.mu.Unlock()
	d.tellLead(target, alarm)
	o.file.wait()
	if reload {
		next := newHostOutbox(d)
		next.load(o.path)
		if !next.pause() {
			t.Fatal("cannot pause the reloaded outbox")
		}
		o = next
		down.Store(false)
		d.federation.Connect("build")
		waitForHostUp(t, d, "build")
		t.Cleanup(func() {
			o.pause()
			o.file.wait()
		})
	}
	return newsOrderFixture{d, s, o, func() []AgentMessage { return far.daemon.agents.unreadFor(leads.ID, lead) }}
}

func newsOrderEntries(o *hostOutbox) []outboxEntry {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.entries)
}

func (f newsOrderFixture) readDuringSave(reads int, failReduced bool) {
	o := f.o
	o.file.wait()
	o.file.mu.Lock()
	defer o.file.mu.Unlock()
	writes := 0
	o.file.write = func(path string, data []byte) error {
		writes++
		if writes <= reads {
			window := newsWorkerID(writes - 1)
			f.hub.readsNews(&connState{viaLink: true, linkPeer: "build"}, coversRest(window))(window)
		} else if failReduced && writes == reads+1 {
			return errors.New("cannot save the smaller batch")
		}
		return atomicfile.WritePrivate(path, data, true)
	}
}

func savedNewsEntries(t *testing.T, o *hostOutbox) []outboxEntry {
	t.Helper()
	data, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved outboxFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	return saved.Entries
}

// TestNewsUrgentPartBeforeRoutineAfterRead checks both wire order and receipt
// order when successive saves each expose another read.
func TestNewsUrgentPartBeforeRoutineAfterRead(t *testing.T) {
	for _, tc := range []struct {
		reload bool
		reads  int
	}{{false, 1}, {true, 1}, {false, 2}} {
		t.Run(fmt.Sprintf("reload=%t/reads=%d", tc.reload, tc.reads), func(t *testing.T) {
			f := queueOrderedNews(t, newsLinesMax, true, tc.reload)
			o := f.o
			entries := newsOrderEntries(o)
			if len(entries) != 2 || len(entries[0].News.Facts) != newsLinesMax ||
				len(entries[1].News.Facts) != 1 || entries[1].News.Facts[0].State != AgentStateDone {
				t.Fatalf("expected failures followed by a finish: %+v", entries)
			}
			first, second := newsParams(t, entries[0].Params), newsParams(t, entries[1].Params)
			if first.DeliveryID == second.DeliveryID || checkNewsBody(t, first.Text, agentMsgMaxText) != newsLinesMax || !strings.Contains(second.Text, "routine-result") {
				t.Fatal("the initial parts do not have distinct IDs and complete rows")
			}
			f.readDuringSave(tc.reads, false)
			var calls []json.RawMessage
			var disk []byte
			var readErr error
			o.mu.Lock()
			o.failCall = func(raw json.RawMessage) error {
				if len(calls) == 0 {
					disk, readErr = os.ReadFile(o.path)
				}
				calls = append(calls, raw)
				return nil
			}
			o.mu.Unlock()
			o.resume()
			eventually(t, "the flusher delivers both parts", 15*time.Second, func() bool { return o.count("build") == 0 })
			if !o.pause() {
				t.Fatal("the flusher did not stop")
			}
			if readErr != nil {
				t.Fatal(readErr)
			}
			mail := f.mail()
			if len(calls) != 2 || len(mail) != 2 {
				t.Fatalf("got %d calls and %d messages", len(calls), len(mail))
			}
			a, b := newsParams(t, calls[0]), newsParams(t, calls[1])
			if a.DeliveryID != first.DeliveryID || b.DeliveryID != second.DeliveryID ||
				mail[0].DeliveryID != a.DeliveryID || mail[1].DeliveryID != b.DeliveryID ||
				mail[0].Text != a.Text || mail[1].Text != b.Text {
				t.Fatalf("expected urgent news before the finish, got %s then %s", a.Text, b.Text)
			}
			var saved outboxFile
			if json.Unmarshal(disk, &saved) != nil || len(saved.Entries) != 2 || saved.Entries[0].ID != entries[0].ID || saved.Entries[1].ID != entries[1].ID ||
				!slices.Equal(saved.Entries[0].News.Facts, entries[0].News.Facts[tc.reads:]) || saved.Entries[0].News.Unsent {
				t.Fatal("the first call did not wait for the reduced selection on disk")
			}
			if checkNewsBody(t, a.Text, agentMsgMaxText) != newsLinesMax-tc.reads || checkNewsBody(t, b.Text, agentMsgMaxText) != 1 || !strings.Contains(b.Text, "routine-result") {
				t.Fatal("unexpected number of rows after the read")
			}
			for i := range newsLinesMax {
				if strings.Contains(a.Text, newsFailure(i, false)) != (i >= tc.reads) {
					t.Fatalf("unexpected delivery for worker %d: %s", i, a.Text)
				}
			}
		})
	}
}
