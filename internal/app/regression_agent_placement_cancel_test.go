package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCancelWhileFindingAMachineKeepsTheTask(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.read, s.worktree, s.repo = true, true, "project"
	s.agents = []spawnAgent{{id: "codex", cmd: "codex", installed: true}}
	s.machines = []spawnMachine{{any: true, up: true}, {up: true}}
	s.machine, s.agent = 0, 0
	s.task.SetText("Check the report")
	s.branch.SetText("agent/report")
	if m.spawnStartAs("test") == nil || !s.starting || !s.placing {
		t.Fatal("Start did not request a machine.")
	}
	late := spawnPlacedMsg{gen: s.gen, start: true, ans: &session.PlaceAnswer{Host: "build"}}
	m.CockpitSpawnKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.CockpitNewAgent()
	if m.Inbox.ck.spawn != s || s.task.Text() != "Check the report" || s.starting || s.placing {
		t.Fatal("Cancel lost the task or left Start pending.")
	}
	if m.applySpawnPlaced(late) != nil || s.place != nil || s.starting {
		t.Fatal("A late reply changed the new sheet.")
	}
	s.machines, s.machine = []spawnMachine{{up: true}}, 0
	s.read, s.worktree = true, false
	if m.spawnStartAs("test") == nil || m.Inbox.ck.spawnDraft != s || !s.starting {
		t.Fatal("A real start must keep its draft until the reply.")
	}
	m.CockpitNewAgent()
	if m.Inbox.ck.spawn == s {
		t.Fatal("The sheet reused a task that is already starting.")
	}
}
