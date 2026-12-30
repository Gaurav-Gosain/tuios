package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestCockpitMap opens the map of the agents view on a lead, a sub lead with
// two agents, and one agent that no other agent started. O shows the map and
// the arrow keys follow the crew. O again shows the agents with the same agent
// selected. The view menu picks the map too, and a new client keeps it.
//
// The map starts in the layout of agents.map_layout. B, the header and the
// view menu go to another layout, the arrow goes back in time, and each keeps
// the selected agent. A new client keeps the layout.
//
// Negative controls: with no parent read, the map has no card "Booking" that
// leads two agents. With the map not in the state file, the new client shows
// the list.
func TestCockpitMap(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	writeConfig(t, base, "[agents]\nmap_layout = \"machines\"\n")
	for _, s := range []string{"home", "ferry"} {
		if out, err := tuiosCLI(t, base, "new", s, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", s, err, out)
		}
	}
	ids := map[string]string{}
	for _, a := range [][4]string{
		{"Harbor-lead", "", "working", "Plans the release"},
		{"Booking", "Harbor-lead", "working", "Splits the refund work"},
		{"Seat-locks", "Booking", "working", "Tests two buyers"},
		{"Refund-rules", "Booking", "needs_input", "May I drop the old table?"},
		{"Night-watch", "", "idle", "All is quiet"},
	} {
		args := []string{"start-agent", "sleep 900", "-s", "ferry", "--name", a[0], "--no-wait", "--low-memory", "--print-id"}
		if a[1] != "" {
			args = append(args, "--parent", ids[a[1]])
		}
		out, err := tuiosCLI(t, base, args...)
		if err != nil {
			t.Fatalf("start %s: %v\n%s", a[0], err, out)
		}
		lines := strings.Fields(out)
		ids[a[0]] = lines[len(lines)-1]
		if out, err := tuiosCLI(t, base, "set-agent-state", a[2], "-s", "ferry", "-w", ids[a[0]], "--harness", "codex", "-m", a[3]); err != nil {
			t.Fatalf("report %s: %v\n%s", a[0], err, out)
		}
	}
	mapShown := func(s tuitest.Screen) bool {
		return containsAll(s.Text(), "Straight from you", "From you to this agent", "Harbor-lead", "Booking", "Seat-locks", "Night-watch")
	}
	selected := func(s tuitest.Screen, name string, want ...string) bool {
		text := s.Text()
		i := strings.Index(text, "From you to this agent")
		return i >= 0 && containsAll(text[i:], append(want, name)...)
	}
	open := func(cols, rows int) *tuitest.Terminal {
		t.Helper()
		term := startIn(t, base, startOpts{args: []string{"attach", "home"}, cols: cols, rows: rows, shippedLooks: true,
			env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}})
		if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
			t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
		}
		windowManagementMode(t, term)
		ckPress(t, term, tuitest.Ctrl('b'), "i")
		waitText(t, term, "the agents view", "New agent", "Harbor-lead")
		return term
	}
	layout := func(term *tuitest.Terminal, what string, want ...string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool { return containsAll(s.Text(), want...) }, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: %v\n%s", what, err, term.Snapshot())
		}
	}
	term := open(200, 50)
	ckPress(t, term, "O")
	layout(term, "the map did not start with the layout of the config", "next crew", "cores", "Straight from you")
	saveCockpitFrames(t, term, "map-machines")
	ckPress(t, term, "B")
	layout(term, "B did not go to Time", "Show more history", "Show less history", "now", "waits for you")
	saveCockpitFrames(t, term, "map-time")
	ckPress(t, term, "B")
	if err := term.WaitFor(mapShown, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: O did not show the map: %v\n%s", err, term.Snapshot())
	}
	ckPress(t, term, "g", "l", "l")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return selected(s, "Refund-rules", "Harbor-lead", "leads 3", "Booking", "leads 2", "needs you")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the arrows did not go from the lead to its sub lead and its first agent: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "map")
	ckPress(t, term, "[")
	layout(term, "[ did not go back in time at the same agent", "Show more history", "Show less history", "Refund-rules", "last 3 min")
	header, x := findText(t, term, "Line")
	mouseClick(t, term, x+1, header, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return mapShown(s) && selected(s, "Refund-rules") }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a click on Line did not show the line at the same agent: %v\n%s", err, term.Snapshot())
	}

	ckPress(t, term, "O")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "Straight from you") && ckHeadingRow(s, "Needs you") > 0 && strings.Count(s.Text(), "Refund-rules") >= 2
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: O did not show the agents again with the same agent: %v\n%s", err, term.Snapshot())
	}
	header, x = findText(t, term, "Board")
	mouseClick(t, term, x+1, header, tuitest.MouseLeft, 0)
	waitText(t, term, "the view menu", "who works for whom")
	r, c := menuRow(term.Screen(), header, "Map")
	mouseClick(t, term, c, r, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return mapShown(s) && selected(s, "Refund-rules") }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the view menu did not show the map at the same agent: %v\n%s", err, term.Snapshot())
	}

	ckPress(t, term, "q")
	again := open(100, 30)
	if err := again.WaitFor(func(s tuitest.Screen) bool {
		return containsAll(s.Text(), "Line", "Harbor-lead", "Booking", "along the line")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a new client did not keep the map: %v\n%s", err, again.Snapshot())
	}
	saveCockpitFrames(t, again, "map-narrow")
	header, x = findText(t, again, "Line")
	mouseClick(t, again, x+1, header, tuitest.MouseLeft, 0)
	waitText(t, again, "the layouts in the view menu", "who works where")
	r, c = menuRow(again.Screen(), header, "Map: machines")
	mouseClick(t, again, c, r, tuitest.MouseLeft, 0)
	layout(again, "the view menu did not show Machines", "next crew", "Harbor-lead", "cores")
	saveCockpitFrames(t, again, "map-machines-narrow")
	alive(t, again, "after the map")
}
