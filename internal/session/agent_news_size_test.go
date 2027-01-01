package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

func newsWorkerID(i int) string {
	return fmt.Sprintf("ab%06d-0000-4000-8000-000000000000", i)
}

func newsFailure(i int, long bool) string {
	text := fmt.Sprintf("failure-%02d", i)
	if long {
		text += strings.Repeat("x", newsWordsMax-len(text)-4) + "-end"
	}
	return text
}

func newsWorkers(t *testing.T, d *Daemon, link *LinkLead, long bool) *Session {
	t.Helper()
	name, label := "workers", "worker"
	if long {
		name, label = strings.Repeat("s", 200), strings.Repeat("€", 40)
	}
	s := makeSessionWithWindow(t, d, name)
	parent := PaneRef{Session: name, Window: s.GetState().Windows[0].ID}
	if err := s.mutateState(func(st *SessionState) error {
		for i := range 60 {
			w := WindowState{ID: newsWorkerID(i), Workspace: 1, CustomName: label, LinkLead: link,
				AgentHarness: "claude-code", AgentState: AgentStateWorking, AgentStateAt: time.Now().UnixNano()}
			if link == nil {
				w.StartedBy, w.AgentLink = &parent, &AgentLink{Root: parent, Depth: 1}
			}
			st.Windows = append(st.Windows, w)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := setNewsFailures(s, long && link == nil); err != nil {
		t.Fatal(err)
	}
	d.flushAgentEnds()
	return s
}

func setNewsFailures(s *Session, long bool) error {
	return s.mutateState(func(st *SessionState) error {
		for i := range 60 {
			w := &st.Windows[i+1]
			if w.AgentState != AgentStateErrored {
				w.AgentState, w.AgentStateAt = AgentStateErrored, time.Now().UnixNano()
			}
			w.AgentMessage = newsFailure(i, long)
		}
		return nil
	})
}

func checkNewsBody(t *testing.T, body string, limit int) int {
	t.Helper()
	n := strings.Count(body, "\n- ")
	if n == 0 || n > newsLinesMax || len(body) > limit || !utf8.ValidString(body) ||
		!strings.HasSuffix(body, "]") || strings.Contains(body, "more. See them") {
		t.Fatalf("Incomplete news with %d rows and %d bytes. The limit is %d bytes.", n, len(body), limit)
	}
	return n
}

func checkNewsMail(t *testing.T, mail []AgentMessage, long bool, limit int) {
	t.Helper()
	var all strings.Builder
	rows := 0
	for _, m := range mail {
		rows += checkNewsBody(t, m.Text, limit)
		all.WriteString(m.Text)
	}
	if long && (strings.Count(all.String(), strings.Repeat("€", 40)) != 60 || strings.Count(all.String(), strings.Repeat("s", 200)) != 60) {
		t.Fatal("The long rows lost a label or session name.")
	}
	if rows != 60 || long && len(mail) <= 3 {
		t.Fatalf("Got %d rows in %d messages.", rows, len(mail))
	}
	for i := range 60 {
		want := "-w " + newsWorkerID(i)[:8] + ") stopped on an error. It said: “" + newsFailure(i, long) + "”"
		if strings.Count(all.String(), want) != 1 {
			t.Fatalf("Expected one complete error from worker %d.", i)
		}
	}
}

func TestNewsLocalBounds(t *testing.T) {
	for _, long := range []bool{false, true} {
		t.Run(fmt.Sprintf("long=%t", long), func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			s := newsWorkers(t, d, nil, long)
			checkNewsMail(t, d.agents.unreadFor(s.ID, s.GetState().Windows[0].ID), long, agentMsgMaxText-256)
		})
	}
}

func newsParams(t *testing.T, raw json.RawMessage) sendAgentMessageParams {
	t.Helper()
	var p sendAgentMessageParams
	if json.Unmarshal(raw, &p) != nil || p.DeliveryID == "" {
		t.Fatal("Missing delivery ID.")
	}
	return p
}

func untilDelivered(send func() error) error {
	for end := time.Now().Add(time.Minute); ; {
		err := send()
		if err == nil || !strings.Contains(err.Error(), deliveryPending) || time.Now().After(end) {
			return err
		}
	}
}

func TestNewsRemoteGrowth(t *testing.T) {
	for _, long := range []bool{false, true} {
		t.Run(fmt.Sprintf("long=%t", long), func(t *testing.T) {
			d, far, _ := startHubAndGatedFar(t)
			waitForHostUp(t, d, "build")
			leads, lead, _ := twoWindowSession(t, far.daemon, "leads")
			link := &LinkLead{Machine: "build", Session: leads.Name(), Window: lead}
			if long {
				link.As = strings.Repeat("h", 60)
			}
			o := d.outbox
			o.file.stopSyncing()
			if !o.pause() {
				t.Fatal("Cannot pause the outbox.")
			}
			s := newsWorkers(t, d, link, long)
			o.file.wait()
			o.mu.Lock()
			entries := slices.Clone(o.entries)
			o.mu.Unlock()
			ids := make(map[string]bool)
			for _, e := range entries {
				p := newsParams(t, e.Params)
				if long && !strings.Contains(p.Text, link.As+":") {
					t.Fatal("The notice lost its host alias.")
				}
				if ids[p.DeliveryID] || e.News == nil || !e.News.Unsent || checkNewsBody(t, p.Text, agentMsgMaxText) != len(e.News.Facts) {
					t.Fatal("Expected one ID and one row per fact in each queued group.")
				}
				ids[p.DeliveryID] = true
				for _, f := range e.News.Facts {
					if !strings.Contains(p.Text, "-w "+f.Window[:8]+")") {
						t.Fatal("The saved rows and facts differ.")
					}
				}
			}
			if len(entries) < 3 {
				t.Fatal("Expected at least three groups.")
			}
			first := entries[0]
			if long {
				o.file.mu.Lock()
				o.file.write = func(path string, data []byte) error {
					if err := setNewsFailures(s, true); err != nil {
						return err
					}
					return atomicfile.WritePrivate(path, data, false)
				}
				o.file.mu.Unlock()
			}
			id := newsParams(t, first.Params).DeliveryID
			lost := errors.New("lost reply")
			o.mu.Lock()
			o.failCall = func(raw json.RawMessage) error {
				p := newsParams(t, raw)
				if p.DeliveryID != id || checkNewsBody(t, p.Text, agentMsgMaxText) != len(first.News.Facts) {
					t.Fatal("The first group changed during the save.")
				}
				if err := untilDelivered(func() error {
					_, err := d.federation.Call(d.ctx, first.Host, "send-agent-message", raw)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				return lost
			}
			o.mu.Unlock()
			if _, err := o.sendNow(first); !errors.Is(err, lost) {
				t.Fatalf("Expected a lost reply. Got %v.", err)
			}
			o.file.wait()
			next := newHostOutbox(d)
			next.file.stopSyncing()
			t.Cleanup(next.stopUploads)
			next.load(o.path)
			seen := first.News.Facts[0].Window
			d.readsNews(&connState{viaLink: true, linkPeer: "build"}, coversRest(seen))(seen)
			retried := false
			next.failCall = func(raw json.RawMessage) error {
				p := newsParams(t, raw)
				if !retried {
					retried = true
					if p.DeliveryID != id || strings.Contains(p.Text, seen[:8]) || checkNewsBody(t, p.Text, agentMsgMaxText) != len(first.News.Facts)-1 {
						t.Fatal("The retry changed ID or included a worker the lead read.")
					}
				}
				return nil
			}
			for i := range entries {
				next.mu.Lock()
				e, _ := next.nextLocked("build")
				next.mu.Unlock()
				if e == nil || e.News == nil || i == 0 && (newsParams(t, e.Params).DeliveryID != id || e.News.Unsent || !slices.Equal(e.News.Facts, first.News.Facts)) {
					t.Fatal("Reload lost the group or changed its identity.")
				}
				if err := untilDelivered(func() error { _, err := next.sendNow(*e); return err }); err != nil {
					t.Fatal(err)
				}
				if !next.remove(e.ID, nil) {
					t.Fatal("Missing acknowledged group.")
				}
			}
			mail := far.daemon.agents.unreadFor(leads.ID, lead)
			for _, m := range mail {
				if !ids[m.DeliveryID] {
					t.Fatal("Unknown or repeated delivery ID.")
				}
				delete(ids, m.DeliveryID)
			}
			if !retried || len(ids) != 0 || next.count("build") != 0 {
				t.Fatal("An expected group is missing.")
			}
			checkNewsMail(t, mail, long, agentMsgMaxText)
		})
	}
}

func TestNewsRemoteBounds(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	e := outboxEntry{Host: "build", To: "lead", Session: "leads", News: &newsRelay{Unsent: true},
		Params: mustJSON(map[string]string{"delivery_id": "first"})}
	for i := range 26 {
		e.News.Facts = append(e.News.Facts, newsFact{Window: newsWorkerID(i), Session: "work", Name: "worker",
			State: AgentStateNone, Ended: "its pane closed", At: time.Now().UnixNano()})
		if i < 23 {
			continue
		}
		raw, selected := d.currentNews(e)
		p := newsParams(t, raw)
		if p.DeliveryID != "first" || checkNewsBody(t, p.Text, agentMsgMaxText) != 24 {
			t.Fatalf("The first group of %d workers must contain 24 rows.", i+1)
		}
		part := e
		part.Params, part.News = raw, selected
		rest := part.remainingNews()
		if i == 23 {
			if rest != nil {
				t.Fatal("Unexpected second group.")
			}
			continue
		}
		if rest == nil || !rest.News.Unsent || !slices.Equal(rest.News.Facts, e.News.Facts[24:]) ||
			newsParams(t, rest.Params).DeliveryID == "first" {
			t.Fatal("Expected the remaining facts under a fresh ID.")
		}
	}
	e.News.Facts = e.News.Facts[:24]
	e.News.As = strings.Repeat("h", 60)
	for i := range e.News.Facts {
		e.News.Facts[i].Session = strings.Repeat("s", 200)
		e.News.Facts[i].Name = strings.Repeat("€", 40)
	}
	raw, selected := d.currentNews(e)
	n := checkNewsBody(t, newsParams(t, raw).Text, agentMsgMaxText)
	part := e
	part.News, part.Params = selected, raw
	if rest := part.remainingNews(); rest == nil || !slices.Equal(rest.News.Facts, e.News.Facts[n:]) {
		t.Fatal("An unsent group must retain the rows that no longer fit.")
	}
	e.News.Unsent = false
	e.News.Facts[1] = newsFact{Window: newsWorkerID(1), State: AgentStateDone, Deferred: true}
	raw, selected = d.currentNews(e)
	p := newsParams(t, raw)
	if p.DeliveryID != "first" || checkNewsBody(t, p.Text, agentMsgMaxText) != 23 ||
		!slices.Equal(selected.Facts, e.News.Facts) || strings.Contains(p.Text, newsWorkerID(1)[:8]) {
		t.Fatal("A retry must keep the attempted group and exclude the deferred finish.")
	}
	for _, f := range e.News.Facts {
		if !f.Deferred && strings.Count(p.Text, f.Window+" ended: its pane closed. Recorded at ") != 1 {
			t.Fatalf("Missing a complete row for %s.", f.Window)
		}
	}
}
