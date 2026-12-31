package app

import "testing"

func TestLearnCanReachThreeAttempts(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.LearnMode = true
	m.SetLearnSpawnInfo(func() LearnSpawnInfo {
		return LearnSpawnInfo{Folder: "/projects/website", Repo: "website", Head: "main", Agents: []LearnSpawnAgent{{ID: "codex", Cmd: "codex"}}}
	})
	cmd := m.CockpitNewAgent()
	m.applySpawnInfo(cmd().(spawnInfoMsg))
	s := m.Inbox.ck.spawn
	if !s.read || s.repo != "website" || len(s.agents) == 0 {
		t.Fatal("The lesson could not load the folder.")
	}
	s.task.SetText("add a footer")
	for range 3 {
		s.step(-1)
	}
	if s.field != spAttempts {
		t.Fatalf("Shift+Tab selected field %d.", s.field)
	}
	m.spawnSetAttempts(s, s.attempts+1)
	m.spawnSetAttempts(s, s.attempts+1)
	if s.attempts != 3 || !s.spawnCanWorktree() {
		t.Fatal("The lesson cannot start three attempts.")
	}
	s.fixedFolder = false
	s.field = spTask
	s.step(-1)
	if s.field != spFolder {
		t.Fatal("The editable folder lost its key.")
	}
}
