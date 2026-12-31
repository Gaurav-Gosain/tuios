package app

import "testing"

func TestEquivalentFolderDoesNotWaitForAnotherRead(t *testing.T) {
	withSidebar(t, false, "left", 28)
	for _, text := range []string{"", ".", "./"} {
		m := inboxOS(t, zeroSettle())
		m.CockpitNewAgent()
		s := m.Inbox.ck.spawn
		s.folder, s.read, s.worktree = "/work", true, false
		s.task.SetText("Check the report")
		s.folderEd.SetText(text)
		s.agents = []spawnAgent{{id: "codex", cmd: "codex", installed: true}}
		s.agent = 0
		s.machines = []spawnMachine{{up: true}}
		s.machine = 0
		s.field = spFolder
		if cmd := m.spawnStartAs("test"); cmd == nil || s.startWhenRead || !s.starting {
			t.Fatalf("Start still waits for folder %q.", text)
		}
	}
}
