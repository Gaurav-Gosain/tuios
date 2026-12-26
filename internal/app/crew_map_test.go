package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/charmbracelet/x/ansi"
)

func crewMapOS(b testing.TB, w, h int, parents []int) *OS {
	b.Helper()
	config.Global.SidebarEnabled = true
	b.Cleanup(func() { config.Global.SidebarEnabled = false })
	states := []string{"working", "needs_input", "working", "done", "idle", "errored", "limit_reached", "unknown"}
	now := time.Now()
	id := func(i int) string { return "agent-" + strconv.Itoa(i) }
	wins := make([]*terminal.Window, 0, len(parents))
	host := &crewHost{stop: func() {}, live: true, agents: map[string]session.CrewAgent{}, samples: map[string]*crewUsage{}}
	for i, up := range parents {
		win := &terminal.Window{ID: id(i), CustomName: "Name" + strconv.Itoa(i), Workspace: 1, AgentHarness: "claude-code",
			AgentState: states[i%len(states)], AgentMessage: "Reads the long plan of the ferry release again", AgentStateAt: now.Add(-5 * time.Minute).UnixNano()}
		a := session.CrewAgent{Window: id(i), Work: "Moves the old bookings to the new table"}
		if i%6 != 5 {
			a.Started = now.Add(-time.Duration(6+i*11%90) * time.Minute).UnixNano()
		}
		if up >= 0 {
			win.StartedBySession, win.StartedByWindow, win.AgentChild = "s", id(up), true
			a.Parent = &session.PaneRef{Session: "s", Window: id(up)}
		}
		wins = append(wins, win)
		host.agents[id(i)] = a
		cpu := float64(i * 7 % 160)
		host.merge(session.CrewMap{Samples: []session.CrewSample{{Window: id(i), At: now.UnixNano(), CPU: &cpu, Memory: int64(i) << 26}}})
	}
	m := &OS{Settings: config.Global, Windows: wins, Width: w, Height: h, SessionName: "s", CurrentWorkspace: 1}
	m.OpenInbox("")
	m.Inbox.agents.on = true
	m.crewShow(true)
	m.Inbox.ck.mp.hosts = map[string]*crewHost{"": host}
	m.Inbox.ck.mp.changed()
	m.renderInbox()
	return m
}

func crewFrame(m *OS) string {
	frame, _, _ := m.renderInbox()
	return ansi.Strip(frame)
}

func crewStar(n int) []int {
	out := make([]int, n)
	out[0] = -1
	return out
}

// TestCrewMapReachesEveryAgent draws crews of many shapes at many sizes in each
// layout, with some agents on a second machine. The frame must have the size of
// the screen and name the selected agent, and the arrow keys must reach each
// agent.
func TestCrewMapReachesEveryAgent(t *testing.T) {
	crews := map[string][]int{
		"one agent":        {-1},
		"no lead":          {-1, -1, -1},
		"one crew":         {-1, 0, 0, 0},
		"three crews":      {-1, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 3, 0, 0},
		"deep":             {-1, 0, 1, 2, 3, 4},
		"two leads":        {-1, 0, 0, -1, 3, 3, -1},
		"a lead that left": {-1, 0, 99, 99, 98},
		"a circle":         {1, 0, -1, 2},
		"a hundred":        crewStar(100),
		"forty crews":      nil,
	}
	wide := []int{-1}
	for k := range 40 {
		wide = append(wide, 0, 1+k*2)
	}
	crews["forty crews"] = wide
	sizes := [][2]int{{50, 14}, {80, 24}, {100, 30}, {120, 35}, {169, 40}, {170, 40}, {200, 55}, {260, 80}}
	for name, parents := range crews {
		for k := range len(sizes) * len(config.AgentsMapLayouts) {
			size, layout := sizes[k/len(config.AgentsMapLayouts)], config.AgentsMapLayouts[k%len(config.AgentsMapLayouts)]
			t.Run(name+" "+layout+" "+strconv.Itoa(size[0]), func(t *testing.T) {
				if len(parents) > 80 && size[0] != 80 && size[0] != 200 {
					t.Skip("the small crews cover this size")
				}
				m := crewMapOS(t, size[0], size[1], parents)
				var placed *crewModel
				draw := func() {
					m.renderInbox()
					mod := m.Inbox.ck.mp.model
					if mod == placed {
						return
					}
					placed = mod
					for i := range mod.nodes {
						if i%5 == 2 {
							mod.nodes[i].e.Host = "macbook"
						}
					}
					m.renderInbox()
				}
				m.crewSetLayout(layout)
				m.Inbox.ck.mp.glide = crewGlide{}
				draw()
				seen, next := map[string]bool{}, []string{}
				visit := func() {
					frame := crewFrame(m)
					r, ok := m.cockpitSelected()
					if !ok {
						t.Fatal("ASSERTION: no agent is selected")
					}
					if title := m.Inbox.ck.agents[r.agent].Title; !strings.Contains(frame, title) {
						t.Fatalf("ASSERTION: the frame does not name the selected agent %s:\n%s", title, frame)
					}
					for _, line := range strings.Split(frame, "\n") {
						if ansi.StringWidth(line) > size[0] {
							t.Fatalf("ASSERTION: a line is wider than %d:\n%s", size[0], line)
						}
					}
					if !seen[r.key] {
						seen[r.key] = true
						next = append(next, r.key)
					}
				}
				visit()
				for len(next) > 0 {
					at := next[0]
					next = next[1:]
					for _, d := range [][2]int{{0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
						m.cockpitSelectKey(at)
						draw()
						m.crewStep(d[0], d[1])
						visit()
					}
				}
				if len(seen) != len(parents) {
					t.Fatalf("ASSERTION: the arrow keys reach %d of %d agents:\n%s", len(seen), len(parents), crewFrame(m))
				}
			})
		}
	}
}

// TestCrewMapMovesOnlyNewMessages sends an old and a new message. A caller that
// gains access to mail gets the old ones as new events, and they must not move.
func TestCrewMapMovesOnlyNewMessages(t *testing.T) {
	for _, measured := range []bool{true, false} {
		m := crewMapOS(t, 200, 55, []int{-1, 0, 0})
		host := m.Inbox.ck.mp.hosts[""]
		if !measured {
			host.sampled = 0
		}
		now := time.Now()
		mail := func(ago time.Duration, title string) session.CrewEvent {
			return session.CrewEvent{At: now.Add(-ago).UnixNano(), Kind: "mail", From: "agent-1", To: "agent-0", Title: title}
		}
		m.applyCrewMap(crewMapMsg{h: host, view: session.CrewMap{Type: "crew_delta", Events: []session.CrewEvent{mail(time.Hour, "An old word"), mail(0, "A new word")}}})
		if n := len(m.Inbox.ck.mp.pulses); n != 1 {
			t.Fatalf("ASSERTION: %d messages move, want 1", n)
		}
		if frame := crewFrame(m); !strings.Contains(frame, "An old word") || !strings.Contains(frame, "A new word") {
			t.Fatalf("ASSERTION: the list does not show both messages:\n%s", frame)
		}
	}
}

// BenchmarkCrewMap50 is a new frame of the map with fifty agents.
func BenchmarkCrewMap50(b *testing.B) {
	parents := []int{-1, 0, 0, 0}
	for i := range 46 {
		parents = append(parents, i%4)
	}
	m := crewMapOS(b, 200, 55, parents)
	b.ReportAllocs()
	for b.Loop() {
		m.cockpitTouch()
		m.renderInbox()
	}
}

// BenchmarkCrewMap50Data is a frame of the map after a new measurement.
func BenchmarkCrewMap50Data(b *testing.B) {
	m := crewMapOS(b, 200, 55, crewStar(50))
	b.ReportAllocs()
	for b.Loop() {
		m.Inbox.ck.mp.changed()
		m.renderInbox()
	}
}

// TestCrewShowsWholeQuestions selects a waiting agent with a long question.
// Each word of the question must be on the screen in Machines and Time.
func TestCrewShowsWholeQuestions(t *testing.T) {
	const question = "Which harbor gets the evening ferry when both Piraeus and Rafina close because of strong wind tomorrow?"
	for _, layout := range []string{config.AgentsMapMachines, config.AgentsMapTime} {
		for _, size := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {200, 55}} {
			t.Run(layout+" "+strconv.Itoa(size[0]), func(t *testing.T) {
				m := crewMapOS(t, size[0], size[1], []int{-1, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2})
				m.Windows[9].AgentMessage = question
				m.crewSetLayout(layout)
				m.Inbox.ck.mp.glide = crewGlide{}
				m.cockpitTouchRows()
				m.renderInbox()
				mod := m.Inbox.ck.mp.model
				m.cockpitSelectKey(mod.nodes[mod.byID["agent-9"]].row.key)
				frame := crewFrame(m)
				for word := range strings.FieldsSeq(question) {
					if !strings.Contains(frame, word) {
						t.Fatalf("ASSERTION: the word %s of the question is not on the screen:\n%s", word, frame)
					}
				}
			})
		}
	}
}

// TestCrewBeltShowsRecordedStates draws ten minutes of one agent, one minute
// for each cell. Each cell must have the state of its minute, a question of a
// few seconds must stay visible, and time without a record must stay empty. The
// last cell has the state of now.
func TestCrewBeltShowsRecordedStates(t *testing.T) {
	const second = int64(time.Second)
	now := 6000 * second
	ago := func(minutes float64) int64 { return now - int64(minutes*60)*second }
	n := crewNode{at: ago(1.5), e: sidebarAgentEntry{State: "errored"}, states: []session.CrewMark{
		{At: ago(8.5), State: "working"}, {At: ago(5.1), State: "needs_input"}, {At: ago(5), State: "working"},
		{At: ago(3.5), State: "done"}, {At: ago(2.5), State: "working"},
	}}
	a := crewAxis{l1: 10, now: now, span: 600 * second}
	want := []crewClass{crewClasses, crewClasses, crewWorks, crewWorks, crewWorks, crewNeeds, crewWorks, crewQuiet, crewWorks, crewStopped, crewStopped}
	if got := a.belt(n.stretches(now)); !slices.Equal(got, want) {
		t.Fatalf("ASSERTION: the belt is %v, want %v", got, want)
	}
	n.states = append(n.states, session.CrewMark{At: n.at, State: "errored"})
	n.at, n.e.State = ago(0.1), "working"
	want[10] = crewWorks
	if got := a.belt(n.stretches(now)); !slices.Equal(got, want) {
		t.Fatalf("ASSERTION: the last cell is not the state of now: %v, want %v", got, want)
	}
}
