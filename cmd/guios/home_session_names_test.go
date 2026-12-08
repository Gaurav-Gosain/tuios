package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func homeSessionsApp() *App {
	home := proto.Home()
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{
		{ID: "s1", Pane: proto.Pane{ID: "p1", Dir: home, Shell: "zsh"}, Panes: []proto.Pane{{ID: "p1", Dir: home, Shell: "zsh"}}},
		{ID: "s2", Pane: proto.Pane{ID: "p2", Dir: home, Shell: "zsh"}, Panes: []proto.Pane{{ID: "p2", Dir: home, Shell: "zsh"}}},
	}
	a.selected = "s1"
	a.sbLabels = a.sessionLabels()
	return a
}

// TestHomeSessionNamesMatchTheRail is a regression test. A
// session in the home folder read "~" as its title and "~" again as its
// folder line in the rail, and the New agent header read "in ~ · ~". The
// Go to picker and the navigator named two home sessions "~" both, where
// the rail showed "~" and "~ · 2".
//
// How this could pass wrongly: the sessions could not be named "~" at all.
// The test first checks that the rail calls them "~" and "~ · 2".
func TestHomeSessionNamesMatchTheRail(t *testing.T) {
	a := homeSessionsApp()
	s1, s2 := &a.st.Sessions[0], &a.st.Sessions[1]
	if a.railName(s1) != "~" || a.railMark(s2) != "2" {
		t.Fatalf("the rail names the sessions %q and %q · %q: the test proves nothing", a.railName(s1), a.railName(s2), a.railMark(s2))
	}

	if _, _, _, line3 := a.sessionLines(s1, nil, false); line3 != "" {
		t.Errorf("ASSERTION: the rail row of a home session shows the folder %q under the title \"~\"", line3)
	}

	want := map[string]string{"s1": "~", "s2": "~ · 2"}
	for _, r := range a.gotoAll() {
		if r.kind == gotoSession && r.title != want[r.sid] {
			t.Errorf("ASSERTION: Go to names session %s %q, the rail %q", r.sid, r.title, want[r.sid])
		}
	}

	a.nav.layout = config.NavigatorLayoutTree
	heads := 0
	for _, r := range a.navRows() {
		if r.head {
			heads++
			if r.title != want[r.sid] {
				t.Errorf("ASSERTION: the navigator names session %s %q, the rail %q", r.sid, r.title, want[r.sid])
			}
		}
	}
	if heads != 2 {
		t.Fatalf("the navigator shows %d session heads, want 2", heads)
	}

	if got := a.spawnFrom(&spawnSheet{folder: proto.Home(), session: "s1"}); got != "in ~" {
		t.Errorf("ASSERTION: the New agent header reads %q, want %q", got, "in ~")
	}
}
