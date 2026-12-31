package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func TestGoToListsLinkedAgents(t *testing.T) {
	m := hostAgentOS(t, federation.StatusUp, "working")
	for i := range m.FederationHosts {
		h := &m.FederationHosts[i]
		if h.Name == "build" {
			h.Sessions[0].Agents = []FederationAgent{{ID: "worker", Title: "compile", State: "working"}}
		}
	}
	m.OpenGotoPickerWith("@host:build")
	rows := m.gotoFiltered()
	if len(rows) != 1 || rows[0].kind != gotoAgent || rows[0].host != "build" || rows[0].session != "a-session" || rows[0].window != "worker" {
		t.Fatalf("Unexpected linked agents %v.", rows)
	}
}
