package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestUsageGeneratedSession(t *testing.T) {
	s := &proto.Session{ID: "id", Panes: []proto.Pane{{ID: "one"}, {ID: "two"}}}
	for _, name := range []string{"session-780e6928", "release"} {
		if name == "release" {
			s.Name = name
		}
		u := usageView{panes: map[string]*paneUsage{
			usageKey(name, "one"): {cpuNow: 1}, usageKey(name, "two"): {cpuNow: 2},
		}}
		rows := u.sessionRows(s, func(id string) string {
			if id != s.ID {
				t.Fatalf("unexpected session %q", id)
			}
			return name
		})
		if len(rows) != 2 || rows[0].p.ID != "two" {
			t.Errorf("%q: got %v", name, rows)
		}
	}
}
