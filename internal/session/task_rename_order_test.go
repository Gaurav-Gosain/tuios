package session

import "testing"

// TestARenameIsAnnouncedAfterTheCardsHaveTheNewName reads the board at the
// moment the daemon announces the new name of a session. A client reads the
// board then, and no later event tells it to read again.
func TestARenameIsAnnouncedAfterTheCardsHaveTheNewName(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, holder, _ := twoWindowSession(t, d, "crew")
	makeSessionWithWindow(t, d, "board")
	added := mustWithin(t, sp, "add-task", map[string]any{"session": "board", "title": "one", "project": crossCardProject})
	card, _ := added["id"].(string)
	mustWithin(t, sp, "claim-task", map[string]any{"session": "board", "id": card, "window": holder})

	var seen []string
	d.manager.mu.Lock()
	next := d.manager.onRename
	d.manager.onRename = func(s *Session, old string) {
		for _, tk := range d.manager.GetSession("board").GetState().Tasks {
			seen = append(seen, tk.HolderSession)
		}
		next(s, old)
	}
	d.manager.mu.Unlock()
	mustWithin(t, sp, "rename-session", map[string]any{"session": "crew", "name": "crew2"})
	if len(seen) != 1 || seen[0] != "crew2" {
		t.Fatalf("the cards named %q when the rename was announced, want crew2", seen)
	}
}
