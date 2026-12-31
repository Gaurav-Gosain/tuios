package app

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNewFolderKeepsTheChosenAgentForStart(t *testing.T) {
	forgetSidebarState(t)
	m := inboxOS(t, zeroSettle())
	started := ""
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "start-agent" {
			t.Fatalf("Unexpected request %q.", verb)
		}
		started, _ = params["agent"].(string)
		return json.RawMessage("{}"), nil
	}, func() string { return "test" })
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.machines = []spawnMachine{{up: true}}
	s.machine, s.agent, s.read, s.worktree = 0, 0, true, false
	one := spawnAgent{id: "claude-code", cmd: "claude", installed: true}
	two := spawnAgent{id: "codex", cmd: "codex", installed: true}
	m.Inbox.ck.spawnLast = one.id
	s.agents = []spawnAgent{one, two}
	s.openList(spAgent)
	m.pickList(s, 1)
	s.task.SetText("Check the report")
	folder := t.TempDir()
	s.folderEd.SetText(folder)
	if read := m.spawnStartAs("test"); read == nil || !s.startWhenRead || s.read {
		t.Fatal("Start did not wait for the folder.")
	}
	start := m.applySpawnInfo(spawnInfoMsg{gen: s.gen, folder: folder, agents: []spawnAgent{two, one}})
	if start == nil {
		t.Fatal("The folder reply did not resume Start.")
	}
	start()
	if started != "codex" {
		t.Fatalf("The task went to %q instead of codex.", started)
	}
}
