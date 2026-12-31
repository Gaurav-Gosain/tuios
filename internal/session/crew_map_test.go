package session

import (
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestCrewMapScope(t *testing.T) {
	d, sp, a, b, remote := mailFixture(t, "read", "mail")
	s := d.manager.GetSession("a")
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: b, To: a, Text: "my inbox"})
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: a, To: b, Subject: "private subject", Text: "private text"})
	c := dialVerb(t, sp)
	got := result(t, callP(c, t, "crew-map", map[string]any{"all_sessions": true}))
	for _, row := range got["agents"].([]any) {
		r := row.(map[string]any)
		if r["window_id"] == remote && (len(r) != len(mailListingFields)+1 || r["limited"] != true) {
			t.Fatalf("mail grant gave %v", r)
		}
	}
	data := string(mustJSON(got))
	if strings.Contains(data, "private") || !strings.Contains(data, "my inbox") || strings.Contains(data, "memory_bytes") {
		t.Fatal(data)
	}
	if d.agents.unreadCounts(s.ID)[a] != 1 {
		t.Fatal("map marked mail read")
	}
}

func TestCrewMapSession(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	c := dialVerb(t, sp)
	setAgentState(t, c, "crew", a, "working", "", "test")
	setAgentState(t, c, "crew", b, "idle", "", "")
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: a, To: b, Subject: "topic", Text: "body"})
	setAgentState(t, c, "crew", b, "none", "", "")
	got := result(t, callP(c, t, "crew-map", map[string]any{"session": "crew"}))
	data := string(mustJSON(got))
	if len(got["agents"].([]any)) != 1 || !strings.Contains(data, "topic") || strings.Contains(data, "body") {
		t.Fatal(data)
	}
	var kinds []string
	for _, e := range got["events"].([]any) {
		kinds = append(kinds, e.(map[string]any)["kind"].(string))
	}
	if strings.Join(kinds, ",") != "started,started,mail,ended" {
		t.Fatal(data)
	}
}

func TestCrewLinkRights(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	c := dialVerb(t, sp)
	setAgentState(t, c, "crew", a, "working", "", "")
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: b, To: a, Text: "private body"})
	s.crew.push(CrewEvent{Kind: "question", FromHost: "west", From: b, To: a, Title: "ready?"})
	s.crew.add("answer", a, b, "yes")
	d.recordAsk(s, a, "lead", askOrigin{}, &WindowState{ID: b}, "done?", "nearly", "idle")
	params := map[string]any{"session": "crew"}
	agent := dialLink(t, sp)
	got := result(t, callP(agent, t, "crew-map", params))
	if len(got["agents"].([]any)) != 1 || len(got["events"].([]any)) != 0 || got["samples"] != nil {
		t.Fatal(got)
	}
	if !d.crewMeter.at.IsZero() {
		t.Fatal("an agent started the meter")
	}
	d.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: []string{"list"}}})
	human := dialVerb(t, LinkHumanSocketPath(sp))
	got = result(t, callP(human, t, "crew-map", params))
	events := got["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["kind"] != "started" {
		t.Fatal(events)
	}
	d.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: []string{"list", "mail"}}})
	got = result(t, callP(human, t, "crew-map", params))
	events = got["events"].([]any)
	if len(events) != 5 || !strings.Contains(string(mustJSON(events)), "private body") {
		t.Fatal(events)
	}
	d.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: []string{"mail"}}})
	wantForbidden(t, "mail alone", callP(human, t, "crew-map", params))
}

func TestCrewAgentFacts(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	ref := PaneRef{Session: s.Name(), Window: a}
	s.setAgentParent(b, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	c := dialVerb(t, sp)
	setAgentState(t, c, "crew", b, "needs_input", "question", "details")
	err := s.mutateState(func(st *SessionState) error {
		w := &st.Windows[1]
		w.AgentHarness = "codex"
		w.AgentMeta = []AgentMetaToken{{Key: "model", Value: "test-model"}, {Key: "context_tokens", Value: "50"}, {Key: "context_window", Value: "200"}, {Key: AgentMetaPrompt, Value: "short brief"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v := d.crewSnapshot(nil, s)
	if len(v.Agents) != 1 {
		t.Fatal(v)
	}
	row := v.Agents[0]
	if row.Window != b || row.Harness != "codex" || row.Model != "test-model" || row.Reason != "question" || row.Since <= 0 || row.Parent == nil || *row.Parent != ref || row.Root == nil || *row.Root != ref || row.Work != "short brief" || row.Context == nil || row.Context.Percent == nil || *row.Context.Percent != 25 || row.Plan != "" || row.Cost != "" {
		t.Fatal(row)
	}
	if len(v.Events) == 0 || v.Events[0].From != a || v.Events[0].To != b {
		t.Fatal(v.Events)
	}
}

func TestCrewTaskHandoff(t *testing.T) {
	titles := map[string]string{}
	events := crewTasks([]TaskState{{ID: "t1", By: "lead", Title: "Test", Holder: "reviewer", History: []TaskEvent{
		{Action: TaskActionClaimed, Holder: remoteHolder("west", "worker"), At: 1},
		{Action: TaskActionReleased, Holder: "worker", At: 2},
		{Action: TaskActionClaimed, Holder: "reviewer", At: 3},
	}}}, nil, titles)
	if len(events) != 2 || events[0].From != "lead" || events[0].To != "worker" || events[0].ToHost != "west" || events[1].FromHost != "west" || events[1].From != "worker" || events[1].To != "reviewer" || events[1].At != 3 || titles["reviewer"] != "Test" {
		t.Fatalf("%+v %+v", events, titles)
	}
}

func TestCrewRingHandoff(t *testing.T) {
	d, _ := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "crew")
	for i := range crewLimit + 9 {
		s.crew.add("read", strconv.Itoa(i), "worker", "")
	}
	rec := s.handoffRecord()
	if len(rec.Crew) != crewLimit || rec.Crew[0].From != "9" {
		t.Fatal(rec.Crew)
	}
	s2 := makeSessionWithWindow(t, d, "copy")
	s2.adoptState(rec.State, rec)
	s2.crew.add("prompt", "lead", "worker", "a\nbrief")
	got := s2.crew.snapshot()
	if len(got) != crewLimit || got[0].From != "10" || got[len(got)-1].Title != "a brief" {
		t.Fatal(got)
	}
}

func TestCrewWatch(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	c, watch := dialVerb(t, sp), dialVerb(t, sp)
	setAgentState(t, c, "crew", a, "working", "", "")
	setAgentState(t, c, "crew", b, "idle", "", "")
	first := result(t, callP(watch, t, "crew-map", map[string]any{"session": "crew", "watch": true}))
	if len(first["agents"].([]any)) != 2 {
		t.Fatal(first)
	}
	setAgentState(t, c, "crew", b, "working", "", "")
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: b, To: a, Text: "report"})
	got := readStreamEvent(t, watch)
	if got["type"] != "crew_delta" || len(got["agents"].([]any)) != 1 || got["agents"].([]any)[0].(map[string]any)["window_id"] != b || len(got["events"].([]any)) != 1 || got["events"].([]any)[0].(map[string]any)["title"] != "report" {
		t.Fatal(got)
	}
	result(t, callP(watch, t, "unsubscribe", nil))
}

func TestCrewWatchLosesAccess(t *testing.T) {
	d, sp, a, _, _ := mailFixture(t, "read")
	c := dialVerb(t, sp)
	result(t, callP(c, t, "crew-map", map[string]any{"session": "a", "watch": true}))
	d.manager.grants.set(a, new(Grants))
	if got := readStreamEvent(t, c); got["type"] != EventSubscriptionEnded || got["reason"] != EndedAccess {
		t.Fatal(got)
	}
}

func TestCrewMeter(t *testing.T) {
	var m crewMeter
	pane := paneProc{window: "worker"}
	roots := map[int]paneProc{5: pane}
	owner := map[int]paneProc{-5: pane, 6: pane}
	start := time.Now()
	for i := range 101 {
		stats := map[int]*procStat{-5: {cpu: time.Duration(i) * 2 * time.Second, rss: 300}, 6: {cpu: time.Duration(i) * time.Second, rss: 100}}
		m.record(start.Add(time.Duration(i)*crewInterval), roots, owner, stats)
		h := m.history["worker"]
		last := h[len(h)-1]
		if last.Memory != 400 || i > 0 && runtime.GOOS != "darwin" && (last.CPU == nil || *last.CPU != 150) || len(h) > 20 || last.At-h[0].At > int64(3*time.Minute) {
			t.Fatalf("sample %d: %+v", i, h)
		}
	}
	m.record(start.Add(time.Hour), nil, nil, nil)
	if len(m.history) != 0 {
		t.Fatal("closed panes retained")
	}
}

func TestCrewEqualEventTimes(t *testing.T) {
	first := CrewMap{
		Agents:  []CrewAgent{{Window: "a"}, {Window: "b"}},
		Events:  []CrewEvent{{Kind: "read", From: "a", At: 1}, {Kind: "task", To: "b", At: 1}},
		Samples: []CrewSample{{Window: "a", At: 1}, {Window: "b", At: 1}},
	}
	w := crewWatch{last: first}
	if diff := w.changes(first); len(diff.Agents)+len(diff.Events)+len(diff.Samples)+len(diff.Removed) != 0 {
		t.Fatalf("repeated unchanged rows: %+v", diff)
	}
	next := CrewMap{Agents: first.Agents[:1], Events: append(first.Events, CrewEvent{Kind: "ended", From: "b", At: 1})}
	if diff := w.changes(next); len(diff.Events) != 1 || diff.Events[0].Kind != "ended" || len(diff.Removed) != 1 || diff.Removed[0] != "b" {
		t.Fatalf("wrong delta: %+v", diff)
	}
}

func TestCrewMailAndAsk(t *testing.T) {
	d, _ := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	d.recordAsk(s, a, "lead", askOrigin{}, &WindowState{ID: b}, "ready?", "yes", "idle")
	d.recordAsk(s, b, "worker", askOrigin{}, &WindowState{ID: a}, "ready?", "partial", "timeout")
	got := d.agents.crewMail(s.ID, "", nil)
	if len(got) != 1 || got[0].Kind != "answer" || got[0].From != b || got[0].To != a || got[0].Title != "yes" {
		t.Fatalf("%+v", got)
	}
	if got := d.agents.crewMail(s.ID, b, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestCrewReadByAgent(t *testing.T) {
	d, sp, a, b, other := mailFixture(t, "read")
	s := d.manager.GetSession("a")
	c := dialVerb(t, sp)
	setAgentState(t, c, "a", a, "working", "", "")
	result(t, callP(c, t, "capture-pane", map[string]any{"window": b}))
	result(t, callP(c, t, "capture-pane", map[string]any{"window": a}))
	wantForbidden(t, "capture another session", callP(c, t, "capture-pane", map[string]any{"window": other, "session": "b"}))
	wantForbidden(t, "map of all sessions", callP(c, t, "crew-map", map[string]any{"all_sessions": true}))
	got := result(t, callP(c, t, "crew-map", nil))
	if len(got["events"].([]any)) != 0 {
		t.Fatal(got)
	}
	reads := 0
	for _, e := range s.crew.snapshot() {
		if e.Kind == "read" {
			reads++
			if e.From != a || e.To != b || e.Title != "" {
				t.Fatal(e)
			}
		}
	}
	if reads != 1 {
		t.Fatalf("got %d read events", reads)
	}
}

func TestCrewPaneWithAdminGrant(t *testing.T) {
	d, sp, a, b, _ := mailFixture(t, "admin")
	s := d.manager.GetSession("a")
	s.crew.add("prompt", a, b, "private brief")
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: a, To: b, Text: "other inbox"})
	got := result(t, callP(dialVerb(t, sp), t, "crew-map", map[string]any{"all_sessions": true}))
	if len(got["events"].([]any)) != 0 || got["samples"] != nil || strings.Contains(string(mustJSON(got)), "private brief") {
		t.Fatal(got)
	}
}

func TestCrewSharesSample(t *testing.T) {
	if !usageSupported {
		t.Skip("no pane usage")
	}
	d, sp := startTestDaemon(t)
	s, a, _ := twoWindowSession(t, d, "crew")
	setAgentState(t, dialVerb(t, sp), "crew", a, "working", "", "")
	if !d.crewMeter.at.IsZero() {
		t.Fatal("sampled before the first view")
	}
	one := d.crewSnapshot(nil, s)
	two := d.crewSnapshot(nil, s)
	if len(one.Samples) != 1 || len(two.Samples) != 1 || one.Samples[0].At != two.Samples[0].At {
		t.Fatalf("samples %v and %v", one.Samples, two.Samples)
	}
}

func TestCrewBusyBoard(t *testing.T) {
	var tasks []TaskState
	for i := range 5 * crewLimit {
		tasks = append(tasks, TaskState{ID: strconv.Itoa(i), History: []TaskEvent{{Action: TaskActionClaimed, At: int64(i + 1), Holder: "pane"}}})
	}
	tasks = append(tasks, TaskState{ID: "last", History: []TaskEvent{{Action: TaskActionClaimed, At: 1, Holder: "old"}, {Action: TaskActionClaimed, At: 6 * crewLimit, Holder: "new"}}})
	events := crewTasks(tasks, nil, map[string]string{})
	if len(events) > 2*crewLimit {
		t.Fatalf("kept %d task events", len(events))
	}
	if last := events[len(events)-1]; last.From != "old" || last.To != "new" {
		t.Fatal(last)
	}
}

func TestCrewWatchEnds(t *testing.T) {
	for _, reason := range []string{"session_closed", "agents_disabled"} {
		t.Run(reason, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			makeSessionWithWindow(t, d, "crew")
			c := dialVerb(t, sp)
			result(t, callP(c, t, "crew-map", map[string]any{"session": "crew", "watch": true}))
			if reason == "session_closed" {
				if err := d.manager.DeleteSession("crew"); err != nil {
					t.Fatal(err)
				}
			} else {
				d.SetAgentsEnabled(false)
			}
			got := readStreamEvent(t, c)
			body, _ := got["body"].(string)
			if got["type"] != EventSubscriptionEnded || got["reason"] != reason || body == "" {
				t.Fatal(got)
			}
			if line, err := c.r.ReadBytes('\n'); err != io.EOF || len(line) != 0 {
				t.Fatalf("expected EOF, got %q, %v", line, err)
			}
		})
	}
}

// TestCrewKeepsStartTimes fills the history past its limit. The start of each
// agent must stay until the agent ends.
func TestCrewKeepsStartTimes(t *testing.T) {
	var r crewTrail
	r.push(CrewEvent{Kind: "started", To: "a", At: 10})
	r.push(CrewEvent{Kind: "started", To: "b", At: 20})
	for i := range 2 * crewLimit {
		r.push(CrewEvent{Kind: "read", From: "a", To: "b", At: int64(100 + i)})
	}
	r.push(CrewEvent{Kind: "ended", From: "b"})
	if got := r.starts(); len(got) != 1 || got["a"] != 10 {
		t.Fatalf("ASSERTION: the starts are %v, want a at 10", got)
	}
	var next, older crewTrail
	next.adopt(r.snapshot(), r.starts(), r.states())
	if got := next.starts(); len(got) != 1 || got["a"] != 10 {
		t.Fatalf("ASSERTION: after an upgrade the starts are %v, want a at 10", got)
	}
	older.adopt([]CrewEvent{{Kind: "started", To: "c", At: 30}, {Kind: "started", To: "d", At: 40}, {Kind: "ended", From: "d"}}, nil, nil)
	if got := older.starts(); len(got) != 1 || got["c"] != 30 {
		t.Fatalf("ASSERTION: from an older daemon the starts are %v, want c at 30", got)
	}
}

// TestCrewKeepsStateChanges drives one agent through more turns than the
// daemon keeps. Each change must be there once, with the newest at the end,
// and the marks must end with the agent.
func TestCrewKeepsStateChanges(t *testing.T) {
	var r crewTrail
	say := func(from, to string) {
		r.lifecycle(SessionEvent{Type: EventAgentState, Window: "a", State: to, hookPrevState: from})
	}
	say("none", "working")
	say("working", "working")
	say("working", "needs_input")
	if got := r.states()["a"]; len(got) != 2 || got[0].State != "working" || got[1].State != "needs_input" || got[1].At < got[0].At {
		t.Fatalf("ASSERTION: the marks are %+v, want working and then needs_input", got)
	}
	for range crewMarks {
		say("needs_input", "working")
		say("working", "needs_input")
	}
	got := r.states()["a"]
	if len(got) != crewMarks || got[crewMarks-1].State != "needs_input" || got[crewMarks-2].State != "working" {
		t.Fatalf("ASSERTION: %d marks, the newest %+v, want %d that end with needs_input", len(got), got[len(got)-2:], crewMarks)
	}
	var next crewTrail
	next.adopt(r.snapshot(), r.starts(), r.states())
	if n := len(next.states()["a"]); n != crewMarks {
		t.Fatalf("ASSERTION: %d marks after an upgrade, want %d", n, crewMarks)
	}
	say("needs_input", "none")
	if got := r.states(); len(got) != 0 {
		t.Fatalf("ASSERTION: an ended agent keeps the marks %v", got)
	}
}

func TestCrewFixLinkedMail(t *testing.T) {
	b := agentBus{boxes: map[string]*agentMailbox{"s": {msgs: []*AgentMessage{
		{Origin: AgentOriginLink, OriginLink: "west", OriginPane: "sky", FromLabel: "elsewhere", To: "motion"},
		{Origin: AgentOriginLink, OriginLink: "west", FromLabel: "sky", To: "motion"},
		{Origin: AgentOriginLink, OriginLink: "west", From: AgentInboxHuman, To: "motion"},
		{Origin: AgentOriginLink, OriginHost: "west", OriginPane: "sky", To: "motion"},
	}}}}
	events := b.crewMail("s", "", nil)
	for i, e := range events {
		if e.FromHost != "west" || e.FromPane != (i == 0) || i == 0 && e.From != "sky" || i > 0 && e.From != "" {
			t.Errorf("sender %d %+v", i, e)
		}
	}
}

func TestCrewFixBriefTitle(t *testing.T) {
	const plain = "Read the design and check the first frame."
	for prompt, want := range map[string]string{
		plain:                                  plain,
		"Read /home/user/README.txt carefully": "Read /home/user/README.txt carefully",
		`Read "/home/user/briefs/gh-1222/burn/day1229/v141-inbox.md" and do it in this checkout.`: "Inbox",
		`Read "/home/user/briefs/trace the_spiral.md" and do it.`:                                 "Trace the spiral",
		`Read "/home/user/briefs/part-of-a-na`:                                                    "Read the brief",
	} {
		if got := CrewTaskTitle(prompt); got != want {
			t.Errorf("%q gives %q, want %q", prompt, got, want)
		}
	}
	var trail crewTrail
	trail.add("prompt", "lead", "worker", "Read /home/"+strings.Repeat("dir/", 32)+"trace-the-spiral.md")
	if got := trail.snapshot()[0].Title; got != "Trace the spiral" {
		t.Errorf("truncated before the filename %q", got)
	}
}

func TestCrewStateFollowsAMovedPane(t *testing.T) {
	d, sp := startTestDaemon(t)
	work, worker, _ := twoWindowSession(t, d, "work")
	review := makeSessionWithWindow(t, d, "review")
	c := dialVerb(t, sp)
	setAgentState(t, c, "work", worker, "working", "", "")
	setAgentState(t, c, "work", worker, "idle", "", "")
	began, marks := work.crew.starts()[worker], work.crew.states()[worker]
	if began == 0 || len(marks) != 2 {
		t.Fatalf("expected a start and two states, got %d and %v", began, marks)
	}
	if _, err := d.moveWindowToSession(work, review, worker, 1, false); err != nil {
		t.Fatal(err)
	}
	row := d.crewSnapshot(nil, review)
	if len(row.Agents) != 1 || row.Agents[0].Window != worker || row.Agents[0].Started != began ||
		!slices.Equal(row.Agents[0].States, marks) {
		t.Fatalf("the move changed the agent history: %+v", row.Agents)
	}
	if work.crew.starts()[worker] != 0 || len(work.crew.states()[worker]) != 0 {
		t.Fatal("the old session keeps the live state of the agent")
	}
	setAgentState(t, c, "review", worker, "working", "", "")
	var rec, previous handoffSession
	roundTripJSON(t, review.handoffRecord(), &rec)
	roundTripJSON(t, work.handoffRecord(), &previous)
	after := rec.CrewMarks[worker]
	if rec.CrewBegan[worker] != began || len(after) != 3 || !slices.Equal(after[:2], marks) || after[2].State != "working" {
		t.Fatalf("the upgrade record lost the earlier states: %v", after)
	}
	next := makeSessionWithWindow(t, d, "copy-review")
	next.adoptState(rec.State, rec)
	if next.crew.starts()[worker] != began || !slices.Equal(next.crew.states()[worker], after) {
		t.Fatal("the new daemon lost the agent history")
	}
	old := makeSessionWithWindow(t, d, "copy-work")
	old.adoptState(previous.State, previous)
	if old.crew.starts()[worker] != 0 || len(old.crew.states()[worker]) != 0 {
		t.Fatal("the new daemon restored the agent history in the old session")
	}
}

func TestCrewShowsTheCurrentSessionOfAParent(t *testing.T) {
	d, sp := startTestDaemon(t)
	work, parent, child := twoWindowSession(t, d, "work")
	review := makeSessionWithWindow(t, d, "review")
	ref := PaneRef{Session: work.Name(), Window: parent}
	work.setAgentParent(child, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	setAgentState(t, dialVerb(t, sp), "work", child, "working", "", "")
	watch := crewWatch{single: work, last: d.crewSnapshot(nil, work)}
	if _, err := d.moveWindowToSession(work, review, parent, 1, false); err != nil {
		t.Fatal(err)
	}
	now := d.crewSnapshot(nil, work)
	want := PaneRef{Session: review.Name(), Window: parent}
	for _, view := range []CrewMap{now, watch.changes(now)} {
		if len(view.Agents) != 1 {
			t.Fatalf("%s has %d agents, want the child", view.Type, len(view.Agents))
		}
		got := view.Agents[0]
		if got.Window != child || got.Parent == nil || *got.Parent != want || got.Root == nil || *got.Root != want {
			t.Fatalf("%s has parent %v and root %v, want %v", view.Type, got.Parent, got.Root, want)
		}
	}
}
