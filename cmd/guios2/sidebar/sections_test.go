package sidebar

import (
	"slices"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

func TestOrderReadsTheSectionsSetting(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", []string{"agents", "files", "sessions"}},
		{config.SidebarDefaultSections, []string{"agents", "files", "sessions"}},
		{"sessions,agents", []string{"sessions", "agents"}},
		{"terminals:40,custom,spacer,git,files", []string{"sessions", "custom", "files"}},
	} {
		if got := Order(c.in); !slices.Equal(got, c.want) {
			t.Errorf("Order(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func sidebarTester(t *testing.T, st *store.Store, o Options) (*ui.Tester, *Sidebar) {
	t.Helper()
	if o.Machine == "" {
		o.Machine = "devbox"
	}
	sb := New(st, o)
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Column().Style(s.Width(theme.SidebarWidth), s.Height(s.Fill), s.Padding(52, 8, 8, 8)).Children(func() { sb.View(st) })
	}, 600, 900, ui.TesterOptions{Dark: true, Now: testNow})
	t.Cleanup(tt.Close)
	t.Cleanup(func() {
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	return tt, sb
}

var testNow = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func newStore(n int) (*store.Store, *fakeDaemon) {
	d := &fakeDaemon{}
	st := store.New(d)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(state(n))
	return st, d
}

func TestSectionsFollowTheSetting(t *testing.T) {
	st, _ := newStore(3)
	order := ui.NewSignal("sessions,agents")
	tt, _ := sidebarTester(t, st, Options{Sections: order, AgentCount: ui.NewSignal(1)})
	if tt.HasText("Files") {
		t.Errorf("files shows though the setting leaves it out")
	}
	a, _ := tt.Find("Agents")
	s0, _ := tt.Find("session 0")
	if a.Y < s0.Y {
		t.Errorf("agents is above the sessions: %v %v", a, s0)
	}
	order.Set("files,sessions")
	tt.Frame()
	if !tt.HasText("Files") || tt.HasText("Agents") {
		t.Errorf("the sections did not follow the setting: %q", tt.Texts())
	}
}

func TestCustomSectionShowsTheCommandsLines(t *testing.T) {
	st, _ := newStore(2)
	custom := ui.NewSignal(config.SidebarCustomConfig{Title: "Status", Command: "printf 'build ok\\nlint ok\\n'"})
	tt, _ := sidebarTester(t, st, Options{Sections: ui.NewSignal("sessions,custom"), Custom: custom})
	deadline := time.Now().Add(5 * time.Second)
	for !tt.HasText("lint ok") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Status") || !tt.HasText("build ok") || !tt.HasText("lint ok") {
		t.Fatalf("no custom lines: %q", tt.Texts())
	}
	custom.Set(config.SidebarCustomConfig{})
	tt.Frame()
	if tt.HasText("Status") || tt.HasText("build ok") {
		t.Errorf("the section stays with no command: %q", tt.Texts())
	}
}

func agentsWith(subs ...daemonclient.SubagentInfo) []client.Agent {
	return []client.Agent{{Window: "a", Session: "s0", Name: "auth refresh", Harness: "claude", SubagentList: subs}}
}

func TestSubagentRowsShowUnderTheAgentsPane(t *testing.T) {
	st, _ := newStore(3)
	start := testNow.Add(-5 * time.Second).UnixNano()
	agents := ui.NewSignalFunc(agentsWith(
		daemonclient.SubagentInfo{ID: "x", Type: "Explore", Description: "find the token code", State: "running", StartedAt: start},
		daemonclient.SubagentInfo{ID: "y", Type: "Plan", Description: "write a plan", State: "done", StartedAt: start, EndedAt: start + int64(2*time.Second), Result: "three steps"},
	), nil)
	tt, _ := sidebarTester(t, st, Options{AgentList: agents})
	for _, x := range []string{"find the token code", "write a plan", "three steps", "2s", "5s"} {
		if !tt.HasText(x) {
			t.Errorf("no %q in %q", x, tt.Texts())
		}
	}
	a, _ := tt.Find("auth refresh")
	x, _ := tt.Find("find the token code")
	b, _ := tt.Find("go test")
	if !(a.Y < x.Y && x.Y < b.Y) {
		t.Errorf("the subagent rows are not under their pane: %v %v %v", a, x, b)
	}
	before := tt.Stats()
	tt.Advance(time.Second)
	tt.Frame()
	d := diff(before, tt.Stats())
	t.Logf("a tick: %+v", d)
	if d.Made != 0 {
		t.Errorf("a tick made %d nodes", d.Made)
	}
	if !tt.HasText("6s") {
		t.Errorf("the running time did not tick: %q", tt.Texts())
	}
	agents.Set(agentsWith(daemonclient.SubagentInfo{ID: "y", Type: "Plan", Description: "write a plan", State: "done", StartedAt: start, EndedAt: start + int64(2*time.Second)}))
	tt.Frame()
	if tt.HasText("find the token code") {
		t.Errorf("a subagent that went still shows")
	}
	if tt.Timers() != 0 {
		t.Errorf("%d timers run with no running subagent", tt.Timers())
	}
}

func TestToggleSubagentsFoldsTheFocusedAgentsRows(t *testing.T) {
	st, _ := newStore(3)
	agents := ui.NewSignalFunc(agentsWith(daemonclient.SubagentInfo{ID: "x", Type: "Explore", Description: "find the token code", State: "done"}), nil)
	var told []string
	tt, sb := sidebarTester(t, st, Options{AgentList: agents, Notify: func(s string) { told = append(told, s) },
		SubagentView: func() config.SidebarSubagentView {
			v := config.DefaultSidebarSubagentView()
			v.Collapse = config.SidebarSubagentCollapseExpanded
			return v
		}})
	if !tt.HasText("find the token code") {
		t.Fatalf("no row: %q", tt.Texts())
	}
	sb.ToggleSubagents()
	tt.Frame()
	if tt.HasText("find the token code") {
		t.Errorf("the rows did not fold")
	}
	if !tt.HasText("1 subagent") && len(tt.Texts()) == 0 {
		t.Errorf("no heading")
	}
	st.FocusPane("s0", "b")
	sb.ToggleSubagents()
	if len(told) != 1 {
		t.Errorf("a toggle on a pane with no agent told %q", told)
	}
}
