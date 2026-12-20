package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestSidebarDonePresentation(t *testing.T) {
	now := time.Unix(1700000000, 0)
	recent := now.Add(-59 * time.Minute).UnixNano()
	for _, tc := range []struct {
		state   string
		seen    bool
		at      int64
		running int
		hold    time.Duration
		want    string
	}{
		{"done", true, recent, 0, 0, "idle"},
		{"done", true, recent, 0, time.Hour, "done"},
		{"done", true, now.Add(-time.Hour).UnixNano(), 0, time.Hour, "idle"},
		{"done", false, now.Add(-2 * time.Hour).UnixNano(), 0, time.Hour, "done"},
		{"done", true, 0, 0, time.Hour, "idle"},
		{"done", true, recent, 1, time.Hour, "waiting"},
		{"idle", false, recent, 0, time.Hour, "idle"},
		{"working", false, recent, 0, time.Hour, "working"},
	} {
		m := &OS{}
		m.Settings.SidebarDoneHold = tc.hold
		e := sidebarAgentEntry{State: tc.state, DoneSeen: tc.seen, StateAt: tc.at, Subagents: tc.running}
		seen, until := e.donePresentation(tc.hold, now)
		if got := displayState(e.State, seen, e.Subagents); got != tc.want {
			t.Errorf("%+v: mark = %q", tc, got)
		}
		if got := m.sidebarAgentTokenValue("state", e, sidebarVariantFull, now).Text; got != tc.want {
			t.Errorf("%+v: state text = %q", tc, got)
		}
		wantDeadline := tc.seen && tc.want == "done"
		if !until.IsZero() != wantDeadline {
			t.Errorf("%+v: unexpected deadline %v", tc, until)
		}
	}
}

func TestSidebarDoneHoldCache(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)
	finished := time.Unix(1700000000, 0)
	now := finished.Add(59 * time.Minute)
	prev := railTimeNow
	railTimeNow = func() time.Time { return now }
	t.Cleanup(func() { railTimeNow = prev })

	w := &terminal.Window{ID: "w", CustomName: "ALPHA", Workspace: 1, AgentState: "done", AgentStateAt: finished.UnixNano()}
	m := &OS{
		Settings: config.Global, Width: 120, Height: 40, SessionName: "s", CurrentWorkspace: 1,
		Windows: []*terminal.Window{w}, SidebarAgentsSeen: true,
	}
	m.Settings.SidebarSections = "agents"
	m.Settings.SidebarShowGlyphs = true
	m.Settings.SidebarAgentRestFold = 0
	m.Settings.SidebarDoneHold = 0
	m.markFocusedAgentSeen(0)
	pal := m.groundUI()
	done := sidebarStyle(nil, pal.Success).Render(agentStateIndicator("done"))
	idle := sidebarStyle(nil, pal.FgMute).Render(agentStateIndicator("idle"))
	check := func(name, want string) {
		t.Helper()
		lines, _ := m.sidebarPanelLines()
		for _, line := range lines {
			if strings.Contains(line, name) && strings.Contains(line, want) {
				return
			}
		}
		t.Fatalf("missing styled mark %q on %s at %v in %q", want, name, now, lines)
	}
	check("ALPHA", idle)
	m.Settings.SidebarDoneHold = time.Hour
	check("ALPHA", done)
	entries := m.agentEntries(m.BuildSessionTree().Sessions)
	if len(entries) != 1 || !entries[0].DoneSeen || sidebarAgentCounts(entries).Done != 0 ||
		sidebarAgentGroup(entries[0].State, entries[0].DoneSeen) != sidebarGroupIdle {
		t.Fatalf("held turn regained attention: %+v", entries)
	}
	// A second visible turn expires later. Its deadline must survive the
	// rebuild when the first mark expires.
	later := finished.Add(10 * time.Minute)
	m.Windows = append(m.Windows, &terminal.Window{
		ID: "b", CustomName: "BRAVO", Workspace: 1, AgentState: "done", AgentStateAt: later.UnixNano(),
	})
	m.markAgentSeen("b")
	now = now.Add(30 * time.Second)
	m.markFocusedAgentSeen(0)
	check("ALPHA", done)
	renders := m.tickStats.Rail
	now = finished.Add(time.Hour - time.Nanosecond)
	check("ALPHA", done)
	if m.tickStats.Rail != renders {
		t.Fatal("rebuilt the rail before the deadline")
	}
	now = finished.Add(time.Hour)
	check("ALPHA", idle)
	check("BRAVO", done)
	now = later.Add(time.Hour)
	check("BRAVO", idle)
	m.markFocusedAgentSeen(0)
	check("ALPHA", idle)
	w.AgentStateAt = now.UnixNano()
	w.AgentCompletionSeq++
	m.markFocusedAgentSeen(0)
	check("ALPHA", done)
}

func TestSidebarDoneWakeBeforeView(t *testing.T) {
	now := time.Now()
	w := &terminal.Window{ID: "w", CustomName: "ALPHA", AgentState: "done", AgentStateAt: now.UnixNano()}
	m := &OS{Windows: []*terminal.Window{w}}
	m.Settings.SidebarDoneHold = time.Minute
	m.markFocusedAgentSeen(0)
	until := now.Add(time.Minute)
	if due, ok := m.nextWake(now); !ok || !due.Equal(until) {
		t.Fatalf("before first view, wake = %v, want %v", due, until)
	}
	if due, ok := m.nextWake(until); ok {
		t.Fatalf("expired window scheduled another wake at %v", due)
	}
}

func TestSidebarDoneIdleExpiry(t *testing.T) {
	now := time.Now()
	first, last := now.Add(time.Minute), now.Add(2*time.Minute)
	m := &OS{renderSkipped: true}
	m.Settings.SidebarDoneHold = 2 * time.Minute
	m.sidebarCache = sidebarRenderCache{valid: true, doneUntil: last}
	m.secondarySidebarCache = sidebarRenderCache{valid: true, doneUntil: first}
	for _, until := range []time.Time{first, last} {
		if due, ok := m.nextWake(now); !ok || !due.Equal(until) {
			t.Fatalf("wake = %v, want %v", due, until)
		}
		m.handleMsg(TickerMsg(until.Add(-time.Nanosecond)))
		if !m.renderSkipped {
			t.Fatal("rendered before the hold expired")
		}
		m.handleMsg(TickerMsg(until))
		if m.renderSkipped || m.sidebarCache.valid || m.secondarySidebarCache.valid {
			t.Fatal("expired hold did not force both rails to redraw")
		}
		now = until
	}
	if due, ok := m.nextWake(now); ok {
		t.Fatalf("expired caches scheduled another wake at %v", due)
	}
}
