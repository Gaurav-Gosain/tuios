package app

import "testing"

func TestShortAgentSheetKeepsTheChosenMachine(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.machines = []spawnMachine{{name: "Any machine", any: true, up: true}, {name: "local", up: true}, {name: "build", host: "build", up: true}}
	s.machine = 2
	l := m.cockpitLook()
	var canvas *ckCanvas
	canvas = canvas.reset(80, 22, l.canvas)
	m.drawSpawnSheet(canvas, l, 0)
	if s.host() != "build" {
		t.Fatalf("The sheet changed the machine to %q.", s.host())
	}
	visible := false
	for _, hit := range s.hits {
		if hit.action == "machine:2" {
			visible = true
		}
	}
	if !visible {
		t.Fatal("The selected machine has no visible row.")
	}
	m.spawnPickMachine(s, 1)
	m.spawnPickMachine(s, 2)
	if s.host() != "build" {
		t.Fatal("The last machine is out of reach.")
	}
}
