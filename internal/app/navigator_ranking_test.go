package app

import (
	"strings"
	"testing"
)

func TestNavigatorLiteralBeforeScattered(t *testing.T) {
	for _, source := range []string{"screen", "history"} {
		t.Run(source, func(t *testing.T) {
			m := navTestOS(t)
			panes := []navPane{{ID: "folder", Cwd: "/data/runs/db/probes"}, {ID: "output"}, {ID: "name", Name: "dbp"}}
			s := navSession{Name: "work", Panes: panes}
			m.navigator.sessions = []navSession{s}
			const q = "dbp"
			m.NavigatorSetQuery(q)
			line := strings.Repeat("a", 180) + "DBP"
			if source == "screen" {
				panes[1].setText([]string{line})
			} else {
				m.navigator.deepQuery = q
				m.navigator.deep = map[string]string{navDeepKey(m.navMachine(&s), s.Name, "output"): line}
			}
			rows := m.navigatorSearchRows()
			if len(rows) != 3 || rows[0].Pane != 2 || rows[1].Pane != 1 || rows[1].Snippet != line {
				t.Fatalf("want name, output, folder, got %+v", rows)
			}
		})
	}
}
