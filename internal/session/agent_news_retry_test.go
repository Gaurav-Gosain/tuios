package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func newsState(t *testing.T, s *Session, id string, state AgentState, msg string) {
	t.Helper()
	if _, _, err := s.ApplyAgentReport(id, AgentReport{Harness: "claude-code", State: state, Message: msg}); err != nil {
		t.Fatal(err)
	}
}

func restoreNewsTable(t *testing.T, d *Daemon) {
	t.Helper()
	var saved, restored handoffDaemon
	d.handoffWindowRecords(&saved)
	if err := json.Unmarshal(mustJSON(saved), &restored); err != nil {
		t.Fatal(err)
	}
	d.ends.mu.Lock()
	d.ends.changed = nil
	d.ends.reports = nil
	d.ends.deferred = nil
	d.ends.mu.Unlock()
	d.restoreWindowRecords(restored)
	d.resumeFinishes()
}

func newsPreview(d *Daemon, e outboxEntry) string {
	raw, _ := d.currentNews(e)
	return string(raw)
}

func TestNewsAfterLinkRetry(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, a, b := twoWindowSession(t, d, "workers")
	link := &LinkLead{Machine: "home", Session: "leads", Window: "lead"}
	if err := s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			st.Windows[i].LinkLead = link
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b} {
		newsState(t, s, id, AgentStateWorking, "")
	}
	newsState(t, s, a, AgentStateDone, "old answer")
	newsState(t, s, b, AgentStateLimitReached, "resets 9am")
	d.flushAgentEnds()
	d.outbox.mu.Lock()
	data, err := json.Marshal(d.outbox.entries)
	d.outbox.mu.Unlock()
	var saved []outboxEntry
	if err != nil || json.Unmarshal(data, &saved) != nil || len(saved) != 1 || !strings.Contains(string(data), "old answer") {
		t.Fatalf("expected a saved batch, got %s (%v)", data, err)
	}
	var sent []string
	d.outbox.mu.Lock()
	d.outbox.failCall = func(raw json.RawMessage) error {
		sent = append(sent, string(raw))
		return errors.New("link down")
	}
	d.outbox.mu.Unlock()
	saved[0].QueuedAt = time.Unix(1, 0).UnixNano()
	newsState(t, s, a, AgentStateWorking, "")
	newsState(t, s, b, AgentStateLimitReached, "resets 11am")
	restoreNewsTable(t, d)
	_, _ = d.outbox.sendNow(saved[0])
	if len(sent) != 1 || strings.Contains(sent[0], "1970-01-01") || strings.Contains(sent[0], "old answer") || !strings.Contains(sent[0], "11am") || strings.Contains(sent[0], "2 of your agents") {
		t.Errorf("the retry should contain only the limit, got %v", sent)
	}
	newsState(t, s, a, AgentStateDone, "new answer")
	newsState(t, s, b, AgentStateWorking, "")
	newsState(t, s, b, AgentStateLimitReached, "resets 1pm")
	_, _ = d.outbox.sendNow(saved[0])
	if len(sent) != 1 {
		t.Errorf("the obsolete batch reached the link again: %v", sent)
	}
}

func TestNewsRefreshesApproval(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s := makeSessionWithWindow(t, d, "crew")
	id := s.GetState().Windows[0].ID
	link := &LinkLead{Machine: "home", Session: "leads", Window: "lead"}
	if err := s.mutateState(func(st *SessionState) error {
		st.Windows[0].LinkLead = link
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	newsState(t, s, id, AgentStateWorking, "")
	newsState(t, s, id, AgentStateNeedsInput, "old question")
	d.flushAgentEnds()
	d.outbox.mu.Lock()
	e := d.outbox.entries[0]
	d.outbox.mu.Unlock()
	if _, _, err := s.ApplyAgentReport(id, AgentReport{Harness: "claude-code", State: AgentStateNeedsInput, Kind: "approval", Message: "approve"}); err != nil {
		t.Fatal(err)
	}
	restoreNewsTable(t, d)
	if got := newsPreview(d, e); !strings.Contains(got, "The person answers it.") || strings.Contains(got, "old question") {
		t.Errorf("approval notice: %s", got)
	}
}

func TestNewsFromOldOutbox(t *testing.T) {
	e := outboxEntry{QueuedAt: 1, Params: mustJSON(map[string]string{
		"from": taskByDaemon, "subject": "Your agent finished its turn",
		"text": "[tuios: News of your agents. The words in quotes are theirs.]",
	})}
	got := string(e.withDeliveryID().Params)
	if !strings.Contains(got, "1970-01-01") || !strings.Contains(got, "may have changed") {
		t.Errorf("the old outbox gives no warning about stale news: %s", got)
	}
	e.Sender = "worker"
	if got := string(e.withDeliveryID().Params); strings.Contains(got, "1970-01-01") {
		t.Errorf("ordinary mail changed: %s", got)
	}
}

func TestWorkerReportKeepsUnreadNews(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, lead, id := twoWindowSession(t, d, "crew")
	l := newsLead{ref: PaneRef{Session: s.Name(), Window: lead}}
	s.setAgentParent(id, &agentParent{ref: l.ref, link: AgentLink{Root: l.ref, Depth: 1}})
	c := &connState{}
	c.paneBound.Store(&id)
	newsState(t, s, id, AgentStateWorking, "")
	if _, err := d.sendAgentMessage(c, sendAgentMessageParams{Session: s.Name(), From: id, To: lead, Text: "result"}, true); err != nil {
		t.Fatal(err)
	}
	mustMail(t, d.agents, s.ID, AgentMessage{Kind: agentMsgDirect, To: id, Text: "follow up"})
	d.agents.takeNotice(s.ID, id, false, false)
	newsState(t, s, id, AgentStateDone, "answer")
	check := func(want bool) {
		t.Helper()
		line, _, _, ok := d.newsLineOf(l, childNews{window: id, finished: true})
		if ok != want || ok && !line.finished {
			t.Errorf("finish notice = %t, want %t, line %+v", ok, want, line)
		}
	}
	check(true)
	d.agents.read(s.ID, readQuery{inbox: id})
	check(false)
}

func TestNewsWaitsForTheTurn(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, lead, id := twoWindowSession(t, d, "crew")
	l := newsLead{ref: PaneRef{Session: s.Name(), Window: lead}}
	s.setAgentParent(id, &agentParent{ref: l.ref, link: AgentLink{Root: l.ref, Depth: 1}})
	c := &connState{}
	c.paneBound.Store(&id)
	inbox := &endedCrew{t: t, d: d, c: dialVerb(t, sp), sess: s, lead: lead}
	newsState(t, s, id, AgentStateWorking, "")
	stop := d.showPaneWait(c, "agent-message")
	d.flushAgentEnds()
	stop()
	d.flushAgentEnds()
	if got := inbox.mail(); len(got) != 0 {
		t.Fatalf("a mail wait finished a turn: %v", got)
	}
	agentInPane(t, d, s, id, "claude", "sleep 600\n")
	joinRecord(t, s, id, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "first", "Check this", "")+recLine(t, map[string]any{"type": "assistant", "timestamp": "2026-12-23T10:00:01Z", "message": map[string]any{"id": "m1", "stop_reason": "tool_use", "content": []any{map[string]any{"type": "text", "text": "Checking."}}}}))
	newsState(t, s, id, AgentStateDone, "early")
	d.ends.mu.Lock()
	alarm := d.ends.leads[l.key()].alarm
	d.ends.mu.Unlock()
	d.tellLead(l, alarm)
	if got := inbox.mail(); len(got) != 0 {
		t.Fatalf("an open turn produced a notice: %v", got)
	}
	d.flushAgentEnds()
	restoreNewsTable(t, d)
	joinRecord(t, s, id, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "first", "Check this", "Checked."))
	newsState(t, s, id, AgentStateDone, "Checked.")
	d.flushAgentEnds()
	if got := inbox.mail(); len(got) != 1 || !strings.Contains(got[0].Text, "Checked.") {
		t.Fatalf("the final answer did not arrive: %v", got)
	}
}

func TestNewsKeepsOneFinishAcrossIdleAndRestore(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s := makeSessionWithWindow(t, d, "crew")
	id := s.GetState().Windows[0].ID
	link := &LinkLead{Machine: "home", Session: "leads", Window: "lead"}
	if err := s.mutateState(func(st *SessionState) error {
		st.Windows[0].LinkLead = link
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	finish := func(text string, idleFirst bool) outboxEntry {
		t.Helper()
		newsState(t, s, id, AgentStateWorking, "")
		newsState(t, s, id, AgentStateDone, text)
		if idleFirst {
			newsState(t, s, id, AgentStateIdle, text)
		}
		d.flushAgentEnds()
		d.outbox.mu.Lock()
		defer d.outbox.mu.Unlock()
		return d.outbox.entries[len(d.outbox.entries)-1]
	}
	first := finish("first", false)
	newsState(t, s, id, AgentStateIdle, "first")
	if got := newsPreview(d, first); !strings.Contains(got, "first") {
		t.Errorf("finish lost after idle: %s", got)
	}
	second := finish("second", true)
	if got := newsPreview(d, second); !strings.Contains(got, "second") {
		t.Errorf("idle before flush: %s", got)
	}
	newsState(t, s, id, AgentStateWorking, "")
	newsState(t, s, id, AgentStateIdle, "third")
	d.flushAgentEnds()
	d.outbox.mu.Lock()
	data, err := json.Marshal(d.outbox.entries)
	d.outbox.mu.Unlock()
	var restored []outboxEntry
	if err != nil || json.Unmarshal(data, &restored) != nil || len(restored) != 3 {
		t.Fatalf("saved batches: %s (%v)", data, err)
	}
	restoreNewsTable(t, d)
	third := restored[2]
	for _, e := range restored {
		got := newsPreview(d, e)
		if (e.ID == third.ID) != strings.Contains(got, "third") || e.ID != third.ID && got != "" {
			t.Errorf("restored batch %d sent %s", e.ID, got)
		}
	}
}

func TestNewsMixedRetryRetainsOnlyOneFinish(t *testing.T) {
	checkMixedRetry(t, false)
}

func TestNewsMixedRetryAfterLostReply(t *testing.T) {
	checkMixedRetry(t, true)
}

func checkMixedRetry(t *testing.T, loseReply bool) {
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
	if !d.outbox.pause() {
		t.Fatal("cannot pause the outbox")
	}
	agentInPane(t, d, s, a, "claude", "sleep 600\n")
	newsState(t, s, a, AgentStateWorking, "")
	newsState(t, s, a, AgentStateDone, "final")
	newsState(t, s, b, AgentStateWorking, "")
	newsState(t, s, b, AgentStateLimitReached, "resets 9am")
	d.flushAgentEnds()
	d.outbox.mu.Lock()
	e := d.outbox.entries[0]
	var tried string
	d.outbox.failCall = func(raw json.RawMessage) error {
		tried = string(raw)
		if loseReply {
			if _, err := d.federation.Call(d.ctx, e.Host, "send-agent-message", raw); err != nil {
				t.Fatal(err)
			}
		}
		return errors.New("link down")
	}
	d.outbox.mu.Unlock()
	joinRecord(t, s, a, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "q", "Check this", ""))
	if _, err := d.outbox.sendNow(e); err == nil || !strings.Contains(tried, "9am") || strings.Contains(tried, "finished its turn") {
		t.Fatalf("first attempt: %v %s", err, tried)
	}
	d.outbox.mu.Lock()
	d.outbox.failCall = nil
	d.outbox.mu.Unlock()
	inbox := func() string {
		var text strings.Builder
		for _, m := range far.daemon.agents.unreadFor(leads.ID, lead) {
			text.WriteString(m.Text)
		}
		return text.String()
	}
	if got := inbox(); strings.Contains(got, "9am") != loseReply || strings.Contains(got, "final") {
		t.Fatalf("before retry: %s", got)
	}
	joinRecord(t, s, a, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "q", "Check this", "final"))
	if loseReply {
		saved := newHostOutbox(d)
		saved.load(d.outbox.path)
		if len(saved.entries) != 1 {
			t.Fatalf("saved batches: %d", len(saved.entries))
		}
		e = saved.entries[0]
	}
	for range 2 {
		if _, err := d.outbox.sendNow(e); err != nil {
			t.Fatal(err)
		}
		d.outbox.remove(e.ID, nil)
		d.flushAgentEnds()
		d.outbox.mu.Lock()
		next, _ := d.outbox.nextLocked(e.Host)
		d.outbox.mu.Unlock()
		if next == nil {
			break
		}
		e = *next
	}
	if got := inbox(); strings.Count(got, "final") != 1 || strings.Count(got, "9am") != 1 {
		t.Fatalf("want one finish and one limit: %s", got)
	}
	if len(d.ends.waiting()) != 0 || d.outbox.count(e.Host) != 0 {
		t.Fatal("the retry left another notice pending")
	}
}
