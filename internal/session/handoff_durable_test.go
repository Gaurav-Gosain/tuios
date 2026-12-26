package session

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHandoffPriorNewsGroup(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	e := outboxEntry{Host: "build", To: "lead", Session: "leads", News: &newsRelay{},
		Params: mustJSON(map[string]string{"delivery_id": "first"})}
	for i := range 25 {
		e.News.Facts = append(e.News.Facts, newsFact{Window: newsWorkerID(i), Session: "work", Name: "worker",
			State: AgentStateNone, Ended: "its pane closed", At: time.Now().UnixNano()})
	}
	params, checked := d.currentNews(e)
	if params == nil || checked == nil || len(checked.Facts) != 25 {
		t.Fatal("the reader stranded a group from an earlier writer")
	}
	p := newsParams(t, params)
	if p.DeliveryID != "first" || strings.Count(p.Text, "its pane closed") != 25 || len(p.Text) > agentMsgMaxText {
		t.Fatalf("the reader changed the original group: %v", p)
	}
}

func TestHandoffPromotedNews(t *testing.T) {
	for _, open := range []bool{true, false} {
		t.Run(map[bool]string{true: "open finish", false: "queued error"}[open], func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
			d.SetAgentNews("root")
			s, lead, id := twoWindowSession(t, d, "crew")
			if !d.outbox.pause() {
				t.Fatal("cannot pause the outbox")
			}
			if err := s.mutateState(func(st *SessionState) error {
				i, err := findWindowStateIndex(st.Windows, id)
				if err != nil {
					return err
				}
				st.Windows[i].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: lead}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			agentInPane(t, d, s, id, "claude", "sleep 600\n")
			newsState(t, s, id, AgentStateWorking, "")
			if open {
				joinRecord(t, s, id, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "first", "private question", ""))
				newsState(t, s, id, AgentStateDone, "early")
			} else {
				newsState(t, s, id, AgentStateErrored, "the build failed")
			}
			w, _ := findWindowState(s.GetState(), id)
			if open && !d.turnOpen(s, w) {
				t.Fatal("the worker needs an open turn")
			}
			l := newsLead{host: "home", ref: PaneRef{Session: "leads", Window: lead}}
			d.ends.take(l.key(), 0)
			e := outboxEntry{Host: l.host, To: lead, Session: "leads", News: &newsRelay{Facts: []newsFact{
				{Window: id, Session: s.Name(), State: w.AgentState, At: time.Now().UnixNano(), Turn: w.CompletionSeq, Deferred: true},
			}}, Params: mustJSON(map[string]string{"delivery_id": "prior", "to": lead, "session": "leads"})}
			rest := e.remainingNews()
			if rest == nil {
				t.Fatal("the sender lost the remaining notice")
			}
			if open {
				other, err := s.AddDaemonWindow("other", nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.mutateState(func(st *SessionState) error {
					i, err := findWindowStateIndex(st.Windows, other.ID)
					if err == nil {
						st.Windows[i].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: lead}
					}
					return err
				}); err != nil {
					t.Fatal(err)
				}
				newsState(t, s, other.ID, AgentStateWorking, "")
				newsState(t, s, other.ID, AgentStateErrored, "already seen")
				d.ends.take(l.key(), 0)
				f := newsFact{Window: other.ID, Session: s.Name(), State: AgentStateErrored, At: time.Now().UnixNano()}
				rest.News.Facts = append([]newsFact{f}, rest.News.Facts...)
				d.readsNews(&connState{viaLink: true, linkPeer: "home"}, coversRest(other.ID))(other.ID)
			}
			queued, _, verr := d.outbox.enqueue(*rest)
			if verr != nil || !d.prepareSavedState() {
				t.Fatalf("the sender could not save the remaining notice: %v", verr)
			}
			next, _ := freshNewsWorker(t, s, newsManifest(t, d, s))
			o := newHostOutbox(next)
			t.Cleanup(o.stopUploads)
			o.load(d.outbox.path)
			if len(o.entries) != 1 || o.entries[0].ID != queued.ID {
				t.Fatalf("the reader restored %d notices", len(o.entries))
			}
			got := o.entries[0]
			params, selected := next.currentNews(got)
			if open {
				if len(got.News.Facts) != 1 || got.News.Facts[0].Window != id {
					t.Fatalf("the new daemon recovered an observed error: %+v", got.News.Facts)
				}
				if params != nil || selected == nil {
					t.Fatalf("the reader lost the open turn: %s", params)
				}
			} else if !strings.Contains(string(got.Params), "the build failed") {
				t.Fatalf("the earlier reader has no error to send: %s", got.Params)
			}
		})
	}
}

func TestHandoffCompactRetry(t *testing.T) {
	for _, tc := range []struct {
		label, name string
		compact     bool
	}{
		{"full", "worker", false},
		{"compact", strings.Repeat("€", 40), true},
	} {
		t.Run(tc.label, func(t *testing.T) {

			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			if !d.outbox.pause() {
				t.Fatal("could not pause delivery")
			}
			e := outboxEntry{Host: "build", To: "lead", Session: "leads", News: &newsRelay{}, Params: mustJSON(map[string]string{"delivery_id": "first"})}
			for i := range 24 {
				e.News.Facts = append(e.News.Facts, newsFact{Window: newsWorkerID(i), Session: strings.Repeat("s", 200), Name: tc.name, State: AgentStateNone, Ended: "its pane closed", At: time.Now().UnixNano()})
			}
			raw, selected := d.currentNews(e)
			if raw == nil || selected == nil || len(selected.Facts) != 24 || strings.Count(newsParams(t, raw).Text, "its pane closed") != 24 {
				t.Fatal("the current reader lost a row")
			}
			id, _, verr := d.outbox.enqueue(e)
			if verr != nil {
				t.Fatal(verr)
			}
			d.outbox.mu.Lock()
			d.outbox.newsEntryLocked(id.ID).News.Unsent = false
			d.outbox.mu.Unlock()
			if !d.prepareSavedState() {
				t.Fatal("could not save the retry")
			}
			if d.outbox.legacyNewsReady() == tc.compact {
				t.Fatal("an older reader can only send the full format")
			}
			saved := savedNewsEntries(t, d.outbox)
			if len(saved) != 1 || saved[0].ID != id.ID || saved[0].News == nil || saved[0].News.Unsent || !slices.Equal(saved[0].News.Facts, e.News.Facts) {
				t.Fatal("the saved retry changed the attempted group")
			}
			retry, _ := d.currentNews(saved[0])
			params := newsParams(t, retry)
			if params.DeliveryID != newsParams(t, id.Params).DeliveryID || strings.Count(params.Text, "its pane closed") != 24 {
				t.Fatal("the saved retry lost its receipt or a row")
			}
		})
	}
}
