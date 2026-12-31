package app

import "testing"

func TestReopenedDraftWaitsForTheCurrentFolder(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.folder, s.repo, s.origin, s.read = s.folder+"/other", "other", "old-origin", true
	s.base.SetText("older")
	s.task.SetText("Check the report")
	m.spawnClose()
	m.CockpitNewAgent()
	if m.Inbox.ck.spawn != s || s.task.Empty() {
		t.Fatal("The sheet lost the task.")
	}
	if s.read || s.origin != "" || s.repo != "" || !s.base.Empty() {
		t.Fatal("The sheet kept data from the previous folder.")
	}
	if cmd := m.spawnStartAs("test"); cmd != nil || !s.startWhenRead {
		t.Fatal("Start did not wait for the folder.")
	}
	m.applySpawnInfo(spawnInfoMsg{gen: s.gen, folder: s.folder + "/other", repo: "other", origin: "old-origin"})
	if s.read {
		t.Fatal("The sheet accepted a reply for another folder.")
	}
}
