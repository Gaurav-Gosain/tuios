package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

func TestCrewFixHumanRoute(t *testing.T) {
	m := crewMapOS(t, 194, 48, crewStar(3))
	mp := &m.Inbox.ck.mp
	mp.hosts[""].events = []session.CrewEvent{
		{Kind: "question", From: "agent-1", To: session.AgentInboxHuman, At: 2},
		{Kind: "answer", From: session.AgentInboxHuman, To: "agent-1", At: 1},
	}
	mp.changed()
	m.cockpitTouchRows()
	crewFrame(m)
	events := mp.model.events
	if len(events) != 2 || events[0].to != "You" || events[1].from != "You" {
		t.Fatalf("wrong endpoints %+v", events)
	}
	in := mp.pen.travel("agent-1", crewEnd(session.AgentInboxHuman))
	out := mp.pen.travel(crewEnd(session.AgentInboxHuman), "agent-1")
	if len(in) < 2 || len(in) != len(out) {
		t.Fatalf("question and answer paths %v %v", in, out)
	}
	for i, pt := range in {
		if out[len(out)-1-i] != pt {
			t.Fatal("answer leaves by a different path")
		}
	}
}

func mapWithQuestion(t *testing.T, w, h int) *OS {
	t.Helper()
	m := crewMapOS(t, w, h, crewStar(12))
	it := askItem("1", "s", "agent-1", "Ice", "Amber")
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.cockpitTouchRows()
	if !m.cockpitSelectKey("i:" + it.ID) {
		t.Fatal("the question has no card")
	}
	return m
}

func TestCrewFixChoices(t *testing.T) {
	m := mapWithQuestion(t, 160, 45)
	frame := crewFrame(m)
	for _, want := range []string{"Name1 asks", "Deploy to staging?", "1  Ice", "2  Amber", "answer"} {
		if !strings.Contains(frame, want) {
			t.Errorf("missing %q in %s", want, frame)
		}
	}
	numberEnter(m, 1)
	if reachedSend(m) || !strings.Contains(lastNote(m), "just appeared") {
		t.Fatalf("early answer %q", lastNote(m))
	}
	settleShown(m)
	it, _ := m.inboxSelected()
	it.Options = []string{"Ice", "Red"}
	if m.inboxOnScreen(&it) {
		t.Fatal("an unseen option is active")
	}
	numberEnter(m, 2)
	if !reachedSend(m) {
		t.Fatalf("settled choice did not reach the client check %q", lastNote(m))
	}
	m.crewShow(false)
	if m.Inbox.shown.visible {
		t.Fatal("choices survived leaving the map")
	}
}

func TestCrewFixChangedChoices(t *testing.T) {
	m := mapWithQuestion(t, 160, 45)
	it, _ := m.inboxSelected()
	it.Options = []string{"red,blue", "green"}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.cockpitTouchRows()
	crewFrame(m)
	settleShown(m)
	if !m.inboxAnswerSettled(it, time.Now()) {
		t.Fatal("visible choices did not settle")
	}
	it.Options = []string{"red", "blue,green"}
	if m.inboxOnScreen(&it) {
		t.Fatal("a choice changed without restarting the display delay")
	}
	m.Width = 120
	if it, ok := m.inboxSelected(); ok && m.inboxOnScreen(&it) {
		t.Fatal("a resize kept a choice active")
	}
}

func TestCrewFixWholeQuestion(t *testing.T) {
	m := mapWithQuestion(t, 80, 30)
	it, _ := m.inboxSelected()
	it.Summary = strings.Repeat("Which set of colors? ", 5) + "Last question."
	it.Options = []string{strings.Repeat("a", 95) + "End", "Amber"}
	show := func() string {
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
		m.cockpitTouchRows()
		return crewFrame(m)
	}
	if frame := show(); !m.inboxOnScreen(&it) || !strings.Contains(frame, "Last question.") || !strings.Contains(frame, "End") || !strings.Contains(frame, "2  Amber") {
		t.Fatal(frame)
	}
	settleShown(m)
	m.ProcessingRemoteKeys = true
	numberEnter(m, 1)
	if reachedSend(m) || !strings.Contains(lastNote(m), "send-keys") {
		t.Fatal("remote keys reached the answer")
	}
	m.ProcessingRemoteKeys = false
	it.Options = []string{strings.Repeat("b", 2000), "Amber"}
	if frame := show(); m.inboxOnScreen(&it) || !strings.Contains(frame, "open choices") {
		t.Fatal(frame)
	}
	it.Options = []string{"No", "Yes"}
	it.Access = &session.AccessAsk{Kind: session.AccessMachine}
	if frame := show(); m.inboxOnScreen(&it) || strings.Contains(frame, "2  Yes") {
		t.Fatal("access decision in map")
	}
}

func TestCrewFixShortMap(t *testing.T) {
	m := mapWithQuestion(t, 80, 15)
	frame := crewFrame(m)
	if !strings.Contains(frame, "open choices") || m.Inbox.shown.visible {
		t.Fatalf("choices in a short map %s", frame)
	}
	settleShown(m)
	numberEnter(m, 1)
	if reachedSend(m) {
		t.Fatal("answered a hidden choice")
	}
	if _, handled := m.mapKey(config.ActionInboxMap); !handled || m.Inbox.ck.mp.on || m.Inbox.SelectedID != "1" {
		t.Fatal("the key lost the selected question")
	}
}

func TestCrewFixYouRow(t *testing.T) {
	m := mapWithQuestion(t, 160, 45)
	frame := crewFrame(m)
	if !strings.Contains(frame, "You  Name1  Deploy") || !strings.Contains(frame, "Name0") {
		t.Fatalf("no question above the lead %s", frame)
	}
	for _, hit := range m.Inbox.ck.hits {
		if hit.kind == ckHitRow && hit.key == "i:1" && hit.x0 == 2 {
			return
		}
	}
	t.Fatal("the You row cannot select the question")
}

func TestCrewFixLinkedSender(t *testing.T) {
	m := crewMapOS(t, 160, 45, crewStar(3))
	mp := &m.Inbox.ck.mp
	mod := mp.model
	i := mod.node("agent-0")
	mod.nodes[i].e.Host = "west"
	h := &crewHost{events: []session.CrewEvent{
		{Kind: "mail", FromHost: "west", From: "agent-0", FromPane: true, To: "agent-1", At: 4},
		{Kind: "mail", FromHost: "west", To: "agent-1", At: 3},
		{Kind: "mail", FromHost: "east", From: "agent-0", FromPane: true, To: "agent-1", At: 2},
		{Kind: "mail", FromHost: "west", From: "agent-0", To: "agent-1", At: 1},
	}}
	mod.readEvents(map[string]*crewHost{"forge": h})
	for k, want := range []string{"Name0", "west", "east", "west"} {
		e := mod.events[k]
		if e.from != want || (e.a == i) != (k == 0) {
			t.Errorf("sender %d %+v", k, e)
		}
	}
	h.sampled = 4
	m.crewPulse(h, h.events)
	if len(mp.pulses) != 1 || mp.pulses[0].from != "agent-0" {
		t.Fatalf("mail routes %+v", mp.pulses)
	}
}

func TestCrewFixEarlyTitle(t *testing.T) {
	m := crewMapOS(t, 194, 48, crewStar(3))
	mp := &m.Inbox.ck.mp
	const id = "0123456789abcdef"
	mp.hosts[""].events = []session.CrewEvent{
		{Kind: "mail", From: id, To: "agent-0", At: 3},
		{Kind: "started", From: "agent-0", To: id, Title: "Data", At: 2},
		{Kind: "started", From: "agent-0", To: "agent-1", Title: "Old name", At: 1},
	}
	mp.changed()
	m.cockpitTouchRows()
	frame := crewFrame(m)
	e := mp.model.events
	if strings.Contains(frame, id[:8]) || e[0].from != "Data" || e[1].to != "Data" || e[2].to != "Name1" || e[1].b != -1 {
		t.Fatalf("events %+v", e)
	}
}

func TestCrewFixTaskCard(t *testing.T) {
	m := crewMapOS(t, 160, 45, crewStar(3))
	mp := &m.Inbox.ck.mp
	h := mp.hosts[""]
	a := h.agents["agent-2"]
	a.Work = `Read "/home/user/briefs/trace-the-spiral.md" and do it in this checkout.`
	h.agents["agent-2"] = a
	h.events = []session.CrewEvent{{Kind: "prompt", From: "agent-0", To: "agent-2", Title: a.Work}}
	mp.changed()
	m.cockpitTouchRows()
	frame := crewFrame(m)
	if strings.Contains(frame, "/home/") || !strings.Contains(frame, "Trace the spiral") {
		t.Fatal(frame)
	}
}

func TestCrewFixDone(t *testing.T) {
	m := crewMapOS(t, 194, 48, crewStar(12))
	for _, w := range m.Windows {
		w.AgentState = "done"
		w.AgentMessage = "The preview is ready."
	}
	m.Settings.SidebarDoneHold = 0
	m.markFocusedAgentSeen(0)
	m.Inbox.ck.placed = nil
	m.cockpitTouchRows()
	frame := crewFrame(m)
	if !strings.Contains(frame, "11 to review") || !strings.Contains(frame, "12 done") || strings.Contains(frame, "idle") {
		t.Fatalf("wrong totals %s", frame)
	}
	p := &m.Inbox.ck.mp.pen
	for i := range p.mod.nodes {
		if got, _ := p.saying(&p.mod.nodes[i]); got != "The preview is ready." {
			t.Fatalf("agent %d shows %q", i, got)
		}
	}
}

func TestCrewFixLeadGoal(t *testing.T) {
	for _, w := range []int{160, 194} {
		m := crewMapOS(t, w, 45, crewStar(12))
		mp := &m.Inbox.ck.mp
		h := mp.hosts[""]
		a := h.agents["agent-0"]
		a.Work = "Build a night sky with a bright white core."
		h.agents["agent-0"] = a
		mp.changed()
		m.cockpitTouchRows()
		frame := crewFrame(m)
		var card []string
		for _, b := range mp.boxes {
			if b.node == mp.model.lead {
				for _, line := range strings.Split(frame, "\n")[b.y0:b.y1] {
					card = append(card, string([]rune(line)[b.x0:b.x1]))
				}
				break
			}
		}
		if !strings.Contains(strings.Join(card, " "), "white core.") || !strings.Contains(strings.Join(card, " "), "Build a night sky") {
			t.Errorf("lead at %d shows %v", w, card)
		}
	}
}

func TestCrewFixHelpers(t *testing.T) {
	m := crewMapOS(t, 194, 45, crewStar(4))
	w := m.Windows[2]
	w.AgentSubagents = 2
	w.AgentSubagentList = []sessiontree.Subagent{{ID: "one", Type: "Field", State: session.SubagentRunning}, {ID: "two", Type: "Focus", State: session.SubagentRunning}}
	m.cockpitTouchRows()
	mp := &m.Inbox.ck.mp
	crewFrame(m)
	n := &mp.model.nodes[mp.model.node(w.ID)]
	m.cockpitSelectKey(n.row.key)
	frame := crewFrame(m)
	if !strings.Contains(frame, "Field, Focus") || strings.Count(frame, "2 helpers") < 2 {
		t.Fatalf("missing helpers %s", frame)
	}
	r := n.row
	r.inline = true
	label, _, _, _ := m.ckRowLine2(mp.pen.l, r, n.e)
	if !strings.Contains(label, "2 helpers") {
		t.Fatalf("compact list says %q", label)
	}
}

func TestCrewFixNoOutput(t *testing.T) {
	m := crewMapOS(t, 160, 45, crewStar(3))
	m.Windows[2].AgentState = "unknown"
	m.Inbox.ck.placed = nil
	m.cockpitTouchRows()
	frame := crewFrame(m)
	if !strings.Contains(frame, "No output") || !strings.Contains(frame, "14%") || strings.Contains(frame, "1 idle") {
		t.Fatalf("unknown status %s", frame)
	}
	p := &m.Inbox.ck.mp.pen
	a := crewAxis{now: 100, span: 100, l1: 10}
	n := crewNode{at: 50, e: sidebarAgentEntry{State: "unknown"}}
	belt := a.belt(n.stretches(a.now))
	if belt[0] != crewClasses || belt[7] != crewUnknown || belt[10] != crewUnknown || crewStretchClass("idle") != crewQuiet {
		t.Fatalf("unknown interval %v", belt)
	}
	stroke, _ := p.strokeOf(crewUnknown)
	if got := p.strokeGlyph(stroke, crewLeft|crewRight); got != "┈" && got != "." {
		t.Errorf("unknown interval shows %q", got)
	}
}

func TestCrewFixShortTime(t *testing.T) {
	m := crewMapOS(t, 160, 45, crewStar(4))
	mp := &m.Inbox.ck.mp
	mp.layout = config.AgentsMapTime
	for i := range mp.model.nodes {
		n := &mp.model.nodes[i]
		n.start = time.Now().Add(-40 * time.Second).UnixNano()
		n.at = n.start
	}
	m.cockpitTouch()
	frame := crewFrame(m)
	if !strings.Contains(frame, "Time 1m") || !strings.Contains(frame, "Show more history") {
		t.Fatal(frame)
	}
	m.crewReach(1)
	if frame = crewFrame(m); !strings.Contains(frame, "Time 2m") {
		t.Fatal(frame)
	}
	m.crewReach(-1)
	crewFrame(m)
	m.crewReach(-1)
	if frame = crewFrame(m); !strings.Contains(frame, "Time 30s") {
		t.Fatal(frame)
	}
}

func TestCrewFixMachineMail(t *testing.T) {
	m := crewMapOS(t, 160, 45, crewStar(4))
	mp := &m.Inbox.ck.mp
	mp.layout = config.AgentsMapMachines
	mod := mp.model
	a, b := mod.node("agent-0"), mod.node("agent-2")
	mod.nodes[b].e.Host = "forge"
	mod.events = []crewLine{
		{kind: "mail", from: "Name0", to: "Name1", title: "Local mail", a: a, b: mod.node("agent-1")},
		{kind: "mail", from: "Name0", to: "Name2", title: "Turn the sky slowly.", a: a, b: b},
	}
	m.cockpitTouch()
	frame := crewFrame(m)
	lines := strings.Split(frame, "\n")
	var rail strings.Builder
	for _, line := range lines {
		if cells := []rune(line); len(cells) > hallLeadEnd {
			rail.WriteString(string(cells[hallLeadEnd:]))
		}
	}
	mail := rail.String()
	if !strings.Contains(mail, "Mail between machines") || !strings.Contains(mail, "Turn the sky slowly.") || strings.Contains(mail, "Local mail") {
		t.Fatal(frame)
	}
	for _, line := range lines {
		if strings.Contains(line, "forge") && strings.Contains(line, "╭") {
			if []rune(line)[hallLeadEnd-1] != '╮' {
				t.Fatalf("unaligned machine columns %q", line)
			}
			return
		}
	}
	t.Fatal("missing machine column")
}
