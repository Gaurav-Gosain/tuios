package app

import "testing"

func TestFolderReadKeepsTheLinkedWorktreeRequirement(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.machines = []spawnMachine{{name: "local", up: true}, {name: "build", host: "build", up: true}}
	s.machine = 1
	s.task.SetText("Check the report")
	s.branch.SetText("agent/report")
	info := spawnInfoMsg{gen: s.gen, folder: s.folder, agents: []spawnAgent{{id: "codex", cmd: "codex", installed: true}}}
	m.applySpawnInfo(info)
	if !s.worktree || s.spawnCanWorktree() {
		t.Fatal("A linked machine accepted a folder outside a repository.")
	}
	if cmd := m.spawnStartAs("test"); cmd != nil || s.field != spWhere || s.starting {
		t.Fatal("Start did not stop at the worktree choice.")
	}
	m.AttachedHost = "build"
	m.applySpawnInfo(info)
	if s.worktree {
		t.Fatal("The machine of the attached session cannot use the folder directly.")
	}
	m.AttachedHost, s.machine = "", 0
	m.applySpawnInfo(info)
	if s.worktree {
		t.Fatal("The local machine cannot use the folder directly.")
	}
}
