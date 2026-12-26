package session

import (
	"strings"
	"testing"
	"time"
)

func TestHandoffFullOutboxKeepsUrgentNews(t *testing.T) {
	for _, limit := range []string{"host", "total"} {
		t.Run(limit, func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			o := d.outbox
			if !o.pause() {
				t.Fatal("cannot pause the outbox")
			}
			n, host := outboxMaxPerHost, "home"
			if limit == "total" {
				n, host = outboxMaxTotal, "elsewhere"
			}
			o.mu.Lock()
			for i := range n {
				o.entries = append(o.entries, outboxEntry{ID: uint64(i + 1), Host: host})
			}
			o.nextID = uint64(n)
			o.mu.Unlock()
			_, root := pendingHandoffNews(t, d, true)
			if d.mailUnchanged(d.agents.highestID()) || len(d.ends.waiting()) == 0 {
				t.Fatal("the handoff lost the unsent notices")
			}
			o.mu.Lock()
			o.entries = nil
			o.mu.Unlock()
			d.flushAgentEnds()
			d.flushAgentEnds()
			o.file.wait()
			o.mu.Lock()
			defer o.mu.Unlock()
			var text strings.Builder
			for _, e := range o.entries {
				if e.To == root {
					text.Write(e.Params)
				}
			}
			checkUrgentNews(t, text.String())
			if len(d.ends.waiting()) != 0 {
				t.Fatal("the queued notices still wait in memory")
			}
		})
	}
}

func TestNewsFullOutboxExitThenFailure(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	d.SetAgentNews("root")
	o := d.outbox
	if !o.pause() {
		t.Fatal("cannot pause the outbox")
	}
	s, root, id := twoWindowSession(t, d, "crew")
	if err := s.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, id)
		if err != nil {
			return err
		}
		st.Windows[i].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: root}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.mu.Lock()
	for i := range outboxMaxPerHost {
		o.entries = append(o.entries, outboxEntry{ID: uint64(i + 1), Host: "home"})
	}
	o.nextID = outboxMaxPerHost
	o.mu.Unlock()
	newsState(t, s, id, AgentStateWorking, "")
	if err := s.SetDaemonWindowAgentState(id, AgentStateNone, ""); err != nil {
		t.Fatal(err)
	}
	d.flushAgentEnds()
	if len(d.ends.waiting()) == 0 {
		t.Fatal("the exit did not wait")
	}
	newsState(t, s, id, AgentStateWorking, "")
	newsState(t, s, id, AgentStateErrored, "second build failed")
	o.mu.Lock()
	o.entries = o.entries[1:]
	o.mu.Unlock()
	d.flushAgentEnds()
	d.flushAgentEnds()
	o.mu.Lock()
	e := o.entries[len(o.entries)-1]
	o.mu.Unlock()
	if e.News == nil || len(e.News.Facts) != 1 || e.News.Facts[0].State != AgentStateErrored {
		t.Fatalf("the previous exit hid the failure: %+v", e.News)
	}
	params, _ := d.currentNews(e)
	if strings.Count(string(params), "second build failed") != 1 {
		t.Fatalf("expected one failure, got %s", params)
	}
}

func TestNewsFullOutboxKeptProcessExit(t *testing.T) {
	for _, mode := range []string{"working", "done", "new failure", "pane departed", "departed then failed", "departure before exit"} {
		t.Run(mode, func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			d.SetAgentNews("root")
			o := d.outbox
			if !o.pause() {
				t.Fatal("cannot pause the outbox")
			}
			s, root, id := twoWindowSession(t, d, "crew")
			if err := s.mutateState(func(st *SessionState) error {
				i, err := findWindowStateIndex(st.Windows, id)
				if err != nil {
					return err
				}
				st.Windows[i].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: root}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			o.mu.Lock()
			for i := range outboxMaxPerHost {
				o.entries = append(o.entries, outboxEntry{ID: uint64(i + 1), Host: "home"})
			}
			o.nextID = outboxMaxPerHost
			o.mu.Unlock()
			newsState(t, s, id, AgentStateWorking, "")
			if mode == "done" {
				newsState(t, s, id, AgentStateDone, "earlier report")
			}
			w, _ := findWindowState(s.GetState(), id)
			if mode == "departure before exit" {
				if err := s.SetDaemonWindowAgentState(id, AgentStateNone, ""); err != nil {
					t.Fatal(err)
				}
				d.flushAgentEnds()
			}
			d.agentEnded(s, &w, "the process exited with status 3", true)
			d.flushAgentEnds()
			if len(d.ends.waiting()) != 1 {
				t.Fatal("the exit did not wait")
			}
			retained := time.Now().UnixNano()
			want := "the process exited with status 3"
			switch mode {
			case "departed then failed":
				if err := s.SetDaemonWindowAgentState(id, AgentStateNone, ""); err != nil {
					t.Fatal(err)
				}
				newsState(t, s, id, AgentStateWorking, "")
				fallthrough
			case "new failure":
				want = "the next build failed"
				newsState(t, s, id, AgentStateErrored, want)
			case "pane departed":
				if err := s.SetDaemonWindowAgentState(id, AgentStateNone, ""); err != nil {
					t.Fatal(err)
				}
			}
			o.mu.Lock()
			o.entries = o.entries[1:]
			o.mu.Unlock()
			d.flushAgentEnds()
			d.flushAgentEnds()
			o.mu.Lock()
			e := o.entries[len(o.entries)-1]
			o.mu.Unlock()
			if e.News == nil || len(e.News.Facts) != 1 || len(d.ends.waiting()) != 0 {
				t.Fatalf("expected one queued report, got %+v", e.News)
			}
			if at := e.News.Facts[0].At; mode != "new failure" && mode != "departed then failed" && (at == 0 || at > retained) {
				t.Fatalf("the retry changed the exit time to %d", at)
			}
			params, _ := d.currentNews(e)
			if strings.Count(string(params), want) != 1 {
				t.Fatalf("expected %q once, got %s", want, params)
			}
		})
	}
}

func TestNewsRetryKeepsLastDeparture(t *testing.T) {
	for _, reason := range []string{"its pane closed", "it left the pane"} {
		t.Run(reason, func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			o := d.outbox
			if !o.pause() {
				t.Fatal("cannot pause the outbox")
			}
			lead := newsLead{host: "home", ref: PaneRef{Session: "leads", Window: "lead"}}
			first := time.Now().Add(-time.Second)
			next := time.Now()
			d.ends.retryNews(lead, &newsRelay{Facts: []newsFact{{
				Window: "worker", Session: "work", Name: "worker", State: AgentStateNone, Ended: "it left the pane", At: first.UnixNano(),
			}}})
			d.ends.add(lead, next, nil, childNews{window: "worker", session: "work", name: "worker", at: next.UnixNano(), gone: reason})
			d.flushAgentEnds()
			o.mu.Lock()
			defer o.mu.Unlock()
			if len(o.entries) != 1 || o.entries[0].News == nil || len(o.entries[0].News.Facts) != 1 {
				t.Fatal("expected one departure")
			}
			f := o.entries[0].News.Facts[0]
			if f.Ended != reason || f.At != next.UnixNano() {
				t.Fatalf("the retry hid a newer departure: %+v", f)
			}
		})
	}
}
