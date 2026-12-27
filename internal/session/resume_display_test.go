package session

import (
	"strings"
	"testing"
	"time"
)

func TestEndedListingConfirmsOnlyRunningConversation(t *testing.T) {
	p := &PTY{ID: "test-pane"}
	w := WindowState{ID: "lead", PTYID: p.ID, AgentHarness: "codex", AgentSessionHarness: "codex", AgentSessionID: "first", AgentState: AgentStateIdle}
	s := &Session{state: &SessionState{Windows: []WindowState{w}}, ptys: map[string]*PTY{p.ID: p}, cwdCache: map[string]string{}, cwdReadAt: time.Now()}
	child := &WindowState{StartedBy: &PaneRef{Session: "old", Window: w.ID}, AgentLink: &AgentLink{Harness: "codex", AgentSessionID: "first"}}
	run, _, _ := resumeLead(child)
	if run == "" || strings.Contains(run, "first") {
		t.Fatal("missing or raw conversation")
	}
	c := NewTUIClient()
	list := func() []SessionInfo { return []SessionInfo{{Name: "new", Windows: s.windowSummaries()}} }
	c.applySessionListing(list(), 0, 2)
	if _, ok := c.LiveAgentRun(run); !ok {
		t.Fatal("live idle lead missing")
	}
	c.forgetLiveRuns(1)
	if _, ok := c.LiveAgentRun(run); !ok {
		t.Fatal("old failure wins")
	}
	c.forgetLiveRuns(3)
	c.applySessionListing(list(), 0, 2)
	if _, ok := c.LiveAgentRun(run); ok {
		t.Fatal("failed refresh left lead active")
	}
	c.applySessionListing(list(), 0, 4)
	if _, ok := c.LiveAgentRun(run); !ok {
		t.Fatal("fresh listing failed to restore lead")
	}
	s.state.Windows[0].AgentSessionID = "second"
	c.applySessionListing(list(), 0, 5)
	if _, ok := c.LiveAgentRun(run); ok {
		t.Fatal("replacement lead")
	}
	s.state.Windows[0] = w
	p.exited = true
	c.applySessionListing(list(), 0, 6)
	if _, ok := c.LiveAgentRun(run); ok {
		t.Fatal("exited lead")
	}
	p.exited = false
	s.state.Windows[0].AgentSessionHarness = "claude-code"
	if s.windowSummaries()[0].AgentRun != "" {
		t.Fatal("different harness")
	}
	child.AgentLink.AgentSessionID = ""
	if run, _, _ := resumeLead(child); run != "" {
		t.Fatal("missing lead identity")
	}
}

func TestEndedRemoteOwnership(t *testing.T) {
	t.Setenv("TUIOS_HOST", "home")
	run := AgentRunID("w", "codex", "lead")
	w := WindowState{LinkLead: &LinkLead{Run: run, Machine: "home", As: "far", Window: "w"}}
	it := AttentionItem{ID: "7", Session: "s", Window: "child", Kind: AttentionResume, AgentSessionID: "private", EndedAt: 100, Since: 200, Ended: "it ended with exit status 1", LastActivity: "Checked routing", LeftOut: []string{"--append-system-prompt"}}
	it.LeadRun, it.LeadMachine, it.LeadAs = resumeLead(&w)
	got, ok := sanitizeHostItem("far", it, time.Now())
	if !ok || got.LeadRun != run || got.AgentSessionID != "" || !got.AgentResume || got.EndedAt != 100 || got.Since != 200 || got.LastActivity != it.LastActivity || len(got.LeftOut) != 1 {
		t.Fatal(got)
	}
	for _, who := range [][2]string{{"elsewhere", "far"}, {"home", "other"}, {"", "far"}} {
		it.LeadMachine, it.LeadAs = who[0], who[1]
		got, _ = sanitizeHostItem("far", it, time.Now())
		if got.LeadRun != "" {
			t.Fatal("wrong link")
		}
	}
}

func TestEndedOfferSurvivesRestartInEitherOrder(t *testing.T) {
	d := new(Daemon)
	fresh := d.resumeItem(resumeOffer{session: "here", window: "child", sessionID: "saved", harness: "claude-code", lead: AgentRunID("w", "codex", "lead"), activity: "Checked routing", argv: []string{"claude", "--resume", "saved"}})
	it := fresh
	it.Ended, it.EndedAt, it.Since = "it ended with exit status 1", 100, 300
	a, _ := recordingAttention()
	a.openResume(it)
	for i := range 2 {
		a.mu.Lock()
		data := a.encodeLocked()
		a.mu.Unlock()
		if len(data) == 0 {
			t.Fatal("missing record")
		}
		b, _ := recordingAttention()
		b.keepsResume = func(AttentionItem) bool { return true }
		if i == 0 {
			b.openResume(fresh)
		}
		b.loadKeeping("", nil, nil, data)
		if i == 1 {
			b.openResume(fresh)
		}
		items := openItems(t, b)
		if len(items) != 1 || items[0].EndedAt != 100 || items[0].Since != 300 || items[0].LastActivity != "Checked routing" || items[0].LeadRun != it.LeadRun || items[0].Summary != fresh.Summary {
			t.Fatal(i, items)
		}
		a = b
	}
	fresh.AgentSessionID = "replacement"
	a.openResume(fresh)
	if got := openItems(t, a); len(got) != 1 || got[0].EndedAt != 0 {
		t.Fatal("old exit on replacement", got)
	}
}

func TestEndedActivityBoundaries(t *testing.T) {
	for _, tc := range []struct {
		e    AgentActivityEntry
		want string
	}{
		{AgentActivityEntry{Kind: ActivityTool, Tool: "bash", Target: "private"}, "Ran a command"},
		{AgentActivityEntry{Kind: ActivityTurnEnd, Text: "Repaired routing\nmore"}, "Repaired routing"},
		{AgentActivityEntry{Kind: ActivitySaid, Text: "claude --resume value"}, ""},
		{AgentActivityEntry{Kind: ActivityState, Text: "question"}, ""},
	} {
		if got := resumeActivity(tc.e); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
	w := WindowState{AgentSessionHarness: "codex", AgentSessionID: "one", AgentLastActivity: "Old work", AgentActivityAt: 100}
	w.setConversation("codex", "two", false)
	if w.AgentLastActivity != "" || w.AgentActivityAt != 0 {
		t.Fatal("activity on replacement")
	}
}

func TestEndedColdOffersWithNoSurvivors(t *testing.T) {
	a, _ := recordingAttention()
	d := &Daemon{manager: &Manager{}, attention: a, agentMatcher: newAgentMatcher(nil), resumeAgents: resumeModeAsk}
	lead := WindowState{ID: "lead", AgentSessionID: "conversation", AgentHarness: "claude-code", AgentSessionHarness: "claude-code", AgentState: AgentStateWorking, AgentLastActivity: "Checked the release"}
	child := lead
	child.ID, child.AgentSessionID, child.AgentLastActivity = "child", "second", "Fixed the redirect"
	child.StartedBy = &PaneRef{Session: "previous", Window: lead.ID}
	child.AgentLink = &AgentLink{Harness: lead.AgentHarness, AgentSessionID: lead.AgentSessionID}
	var offers []resumeOffer
	for _, w := range []WindowState{lead, child} {
		saved := w
		clearLiveAgent(&w)
		o, ok := d.resumeOfferFor("store", &saved)
		if !ok || o.activity != saved.AgentLastActivity || w.AgentState != AgentStateNone {
			t.Fatal("cold offer", o)
		}
		offers = append(offers, o)
	}
	d.applyResumeOffers(offers)
	d.continueResumes()
	rows := openItems(t, a)
	if len(rows) != 2 || rows[0].Batch == "" || rows[0].Batch != rows[1].Batch {
		t.Fatal("missing batch", rows)
	}
	for _, it := range rows {
		if it.Ended != "" || it.EndedAt != 0 || it.LastActivity == "" || it.Since <= 0 || (it.LeadRun != "") != (it.Window == child.ID) {
			t.Fatalf("unexpected cold offer %+v", it)
		}
	}
}

func TestEndedDirectExitPreservesActivityAndTime(t *testing.T) {
	for _, led := range []bool{false, true} {
		a, _ := recordingAttention()
		d := &Daemon{manager: &Manager{}, attention: a, agentMatcher: newAgentMatcher(nil), resumeAgents: resumeModeAsk}
		p := &PTY{ctx: t.Context(), ID: "test-pane", windowID: "worker", exited: true, exitCode: 1, exitedAt: 200, keepOpen: &exitNote{direct: &directAgent{Led: led}}}
		w := WindowState{ID: p.windowID, PTYID: p.ID, AgentHarness: "claude-code", AgentSessionHarness: "claude-code", AgentSessionID: "one",
			AgentLaunch:       &AgentLaunch{Harness: "claude-code", SessionID: "one", Led: led},
			AgentLastActivity: "Checked redirects", AgentActivityAt: 100, AgentState: AgentStateWorking,
			StartedBy: &PaneRef{Window: "lead"}, AgentLink: &AgentLink{Harness: "codex", AgentSessionID: "conversation"}}
		s := &Session{state: &SessionState{Windows: []WindowState{w}}}
		s.setName("store")
		if !d.keepEndedAgent(s, p, false) {
			t.Fatal("no offer for failed agent", led)
		}
		got := openItems(t, a)
		if len(got) != 1 || got[0].Ended != "it ended with exit status 1" || got[0].EndedAt != 200 || got[0].Since <= 200 || got[0].LastActivity != w.AgentLastActivity || (got[0].LeadRun != "") != led {
			t.Fatal("wrong offer", got)
		}
		p.exitCode = 0
		if d.keepEndedAgent(s, p, false) {
			t.Fatal("normal exit")
		}
		p.exitCode = exitInterrupted
		if d.keepEndedAgent(s, p, false) {
			t.Fatal("requested stop")
		}
	}
}
