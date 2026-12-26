package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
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

func (f newsOrderFixture) adopt(t *testing.T) *hostOutbox {
	t.Helper()
	var record, restored handoffDaemon
	var workers handoffSession
	f.hub.handoffWindowRecords(&record)
	roundTripJSON(t, record, &restored)
	roundTripJSON(t, f.workers.handoffRecord(), &workers)
	next := NewDaemon(&DaemonConfig{
		SocketPath:          filepath.Join(t.TempDir(), "next"),
		DisableAutoRestore:  true,
		AgentDetectInterval: -1,
		Hosts:               []federation.Host{{Name: "build", Addr: "unused"}},
		HostDial:            f.hub.hostDial,
	})
	t.Cleanup(next.Stop)
	if !next.outbox.pause() {
		t.Fatal("cannot pause the new outbox")
	}
	next.restoreWindowRecords(restored)
	if _, _, err := next.adoptSession(workers, nil, nil); err != nil {
		t.Fatal(err)
	}
	next.outbox.load(f.o.path)
	adopted := next.manager.GetSessionByID(f.workers.ID)
	if adopted == nil {
		t.Fatal("the new daemon did not adopt the worker session")
	}
	for i := range 2 {
		id := newsWorkerID(i)
		old, _ := findWindowState(f.workers.GetState(), id)
		cur, ok := findWindowState(adopted.GetState(), id)
		if !ok || cur.AgentState != AgentStateErrored || cur.AgentStateAt != old.AgentStateAt {
			t.Fatalf("worker %s changed state during handoff", id)
		}
	}
	if next.ends.wasTold("build/", newsWorkerID(0), 0) {
		t.Fatal("the new daemon inherited the read stamp")
	}
	next.federation.Start(next.ctx)
	next.resumeFinishes()
	waitForHostUp(t, next, "build")
	return next.outbox
}

// TestNewsObservedReadAcrossHandoff checks the body even after a lost reply.
// A receiver that remembers the ID can hide an incorrect retry.
func TestNewsObservedReadAcrossHandoff(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		attempted, stored, adopt, failSave bool
	}{
		{"same-daemon", false, false, false, false},
		{"first-selection", false, false, true, false},
		{"failed-call", true, false, true, false},
		{"lost-reply", true, true, true, false},
		{"failed-reduction-save", false, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := queueOrderedNews(t, 2, false, false)
			o := f.o
			entries := newsOrderEntries(o)
			if len(entries) != 1 || len(entries[0].News.Facts) != 2 {
				t.Fatalf("expected a single two-worker batch: %v", entries)
			}
			original := entries[0]
			id := newsParams(t, original.Params).DeliveryID
			lost := errors.New("link failed")
			if tc.attempted {
				o.failCall = func(raw json.RawMessage) error {
					p := newsParams(t, raw)
					if p.DeliveryID != id || checkNewsBody(t, p.Text, agentMsgMaxText) != 2 {
						t.Fatalf("unexpected first attempt: %s", raw)
					}
					if tc.stored {
						if _, err := f.hub.federation.Call(f.hub.ctx, "build", "send-agent-message", raw); err != nil {
							t.Fatal(err)
						}
					}
					return lost
				}
				if _, err := o.sendNow(original); !errors.Is(err, lost) {
					t.Fatalf("expected a link failure, got %v", err)
				}
			}
			check := func(p sendAgentMessageParams) {
				t.Helper()
				if p.DeliveryID != id || checkNewsBody(t, p.Text, agentMsgMaxText) != 1 ||
					strings.Contains(p.Text, newsFailure(0, false)) || !strings.Contains(p.Text, newsFailure(1, false)) {
					t.Errorf("the retry changed ID or included the observed failure: %s", p.Text)
				}
			}
			f.readDuringSave(1, tc.failSave)
			calls := 0
			o.failCall = func(raw json.RawMessage) error {
				calls++
				check(newsParams(t, raw))
				return lost
			}
			_, err := o.sendNow(original)
			if tc.failSave {
				if err == nil || calls != 0 {
					t.Fatal("a failed save must prevent the call")
				}
			} else if !errors.Is(err, lost) || calls != 1 {
				t.Errorf("expected one reduced call before handoff, got %d and %v", calls, err)
			}
			o.file.wait()
			if !f.hub.ends.wasTold("build/", newsWorkerID(0), original.News.Facts[0].At) {
				t.Fatal("the linked reader did not observe the first failure")
			}
			if got := f.mail(); tc.stored && len(got) != 1 || !tc.stored && len(got) != 0 {
				t.Fatalf("unexpected mail before handoff: %v", got)
			}
			saved := savedNewsEntries(t, o)
			if len(saved) != 1 || saved[0].ID != original.ID || saved[0].News.Unsent != tc.failSave ||
				!slices.Equal(saved[0].News.Facts, original.News.Facts[1:]) {
				t.Errorf("the reduced selection did not survive on disk: %+v", saved)
			}
			if len(saved) == 1 {
				check(newsParams(t, saved[0].Params))
			}
			if tc.adopt {
				o = f.adopt(t)
			}
			retry := newsOrderEntries(o)
			if len(retry) != 1 || retry[0].ID != original.ID {
				t.Fatalf("expected the original queue ID after handoff: %+v", retry)
			}
			delivered := 0
			o.failCall = func(raw json.RawMessage) error {
				delivered++
				check(newsParams(t, raw))
				return nil
			}
			if _, err := o.sendNow(retry[0]); err != nil || delivered != 1 || !o.remove(original.ID, nil) {
				t.Fatalf("retry failed: calls %d, error %v", delivered, err)
			}
			mail := f.mail()
			if len(mail) != 1 || mail[0].DeliveryID != id || o.count("build") != 0 ||
				strings.Contains(mail[0].Text, newsFailure(0, false)) != tc.stored || strings.Count(mail[0].Text, newsFailure(1, false)) != 1 {
				t.Fatalf("expected one delivery with the original ID: %v", mail)
			}
		})
	}
}

func TestNewsObservedReadThenRevisedError(t *testing.T) {
	for _, again := range []bool{false, true} {
		t.Run(fmt.Sprintf("read_revision_%t", again), func(t *testing.T) {
			f := queueOrderedNews(t, 2, false, false)
			d, s := f.hub, f.workers
			id := newsWorkerID(0)
			entries := newsOrderEntries(f.o)
			if len(entries) != 1 || len(entries[0].News.Facts) != 2 {
				t.Fatal("Expected two errors in one entry.")
			}
			e := entries[0]
			cs := &connState{viaLink: true, linkPeer: "build"}
			until := AgentStateErrored.Name()
			states := map[string]bool{until: true}
			deadline := make(chan struct{})
			close(deadline)
			_, verr := d.waitTellsNews(cs, states, func(w string) bool { return w == id }, func() (any, *verbError) {
				return d.waitAgentState(s, id, until, states, deadline)
			})
			if verr != nil || !d.ends.wasTold("build/", id, e.News.Facts[0].At) {
				t.Fatalf("The wait did not record the first error. Got %v.", verr)
			}
			newsState(t, s, id, AgentStateErrored, "revised-detail")
			w, ok := findWindowState(s.GetState(), id)
			if !ok || d.ends.wasTold("build/", id, w.AgentStateAt) || len(d.ends.waiting()) != 0 {
				t.Fatal("Expected a newer report without a replacement notice.")
			}
			if again {
				d.readsNews(cs, coversRest(id))(id)
			}
			check := func(reader *Daemon, entry outboxEntry) {
				t.Helper()
				raw, _ := reader.currentNews(entry)
				p := newsParams(t, raw)
				if p.DeliveryID != newsParams(t, e.Params).DeliveryID || strings.Contains(p.Text, "revised-detail") == again ||
					strings.Contains(p.Text, newsFailure(0, false)) || !strings.Contains(p.Text, newsFailure(1, false)) {
					t.Fatalf("The retry lost a current error or restored an old one. Got %s.", p.Text)
				}
			}
			check(d, e)
			if !d.prepareSavedState() {
				t.Fatal("The daemon could not prepare the outbox.")
			}
			next := f.adopt(t)
			got := newsOrderEntries(next)
			if len(got) != 1 || got[0].ID != e.ID {
				t.Fatal("The queue entry changed during handoff.")
			}
			check(next.d, got[0])
		})
	}
}
