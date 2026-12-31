package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestPendingMachineSelectionKeepsTheSubmittedTask(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.read, s.worktree, s.repo = true, true, "project"
	s.machines = []spawnMachine{{any: true, up: true}, {up: true}}
	s.agents = []spawnAgent{{id: "codex", cmd: "codex"}, {id: "claude-code", cmd: "claude"}}
	s.machine, s.agent = 0, 0
	s.task.SetText("Check the report")
	s.branch.SetText("agent/report")
	s.hits = []ckHit{{x0: 1, y0: 1, x1: 8, y1: 2, action: "agent:1"}, {x0: 1, y0: 2, x1: 8, y1: 3, action: "cancel"}}
	if m.spawnStartAs("test") == nil || !s.starting || !s.placing {
		t.Fatal("Start did not request a machine.")
	}
	m.CockpitSpawnKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m.CockpitSpawnPaste("another task")
	m.spawnClick(2, 1)
	if s.task.Text() != "Check the report" || s.agentID() != "codex" {
		t.Fatal("Input after Start changed the submitted request.")
	}
	m.spawnClick(2, 2)
	if m.Inbox.ck.spawn != nil {
		t.Fatal("Cancel did not close the sheet.")
	}
}
