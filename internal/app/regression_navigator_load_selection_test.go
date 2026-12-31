package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"testing"
)

func TestNavigatorSessionBecomesPanesAfterLoad(t *testing.T) {
	for _, layout := range []string{config.NavigatorLayoutFlat, config.NavigatorLayoutCards} {
		t.Run(layout, func(t *testing.T) {
			m := openNavOS(t)
			nav := &m.navigator
			nav.layout = layout
			nav.sessions = []navSession{{Host: "build", Name: "api"}, {Host: "build", Name: "jobs"}}
			m.NavigatorSelect(1)
			m.ApplyNavigatorLoaded(NavigatorLoadedMsg{Gen: nav.gen, Sessions: []navSession{
				{Host: "build", Name: "api", Panes: []navPane{{ID: "a", Workspace: 1}, {ID: "b", Workspace: 1}}},
				{Host: "build", Name: "jobs", Panes: []navPane{{ID: "c", Workspace: 1}, {ID: "d", Workspace: 1, Focused: true}}},
			}})
			r, s, ok := m.navigatorTarget()
			if !ok || r.Kind != navRowPane || s.Name != "jobs" || s.Panes[r.Pane].ID != "d" {
				t.Fatalf("got row %+v, want the focused pane in jobs", r)
			}
		})
	}
}
