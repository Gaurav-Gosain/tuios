package session

import (
	"os"
	"slices"
	"strings"
)

func unsavedNotePath(socketPath string) string { return socketPath + ".unsaved" }

func (d *Daemon) unsavedAtStop(sessions []*Session) []string {
	var out []string
	for _, sess := range sessions {
		if sess.saveFailed.Load() {
			out = append(out, "session "+sess.Name())
		}
	}
	slices.Sort(out)
	for _, f := range []struct {
		file *fileSaver
		what string
	}{
		{&d.access.file, "the saved access"}, {&d.access.allowed, "the saved access"}, {&d.attention.file, "the Inbox"},
		{&d.outbox.file, "the mail for other machines"}, {&d.agents.deliveries.file, "the mail receipts"},
		{&d.dispatch.file, "the task queue"}, {&d.conversations.file, "the ended conversations"}, {&d.reviewNotes.file, "the review notes"},
	} {
		if f.file.pending() && !slices.Contains(out, f.what) {
			out = append(out, f.what)
		}
	}
	return out
}

func noteUnsaved(socketPath string, what []string) {
	path := unsavedNotePath(socketPath)
	if len(what) == 0 {
		_ = os.Remove(path)
		return
	}
	if err := os.WriteFile(path, []byte(strings.Join(what, "\n")), 0o600); err != nil {
		LogError("Failed to say what was not saved: %v", err)
	}
}

// TakeUnsavedNote returns what the daemon of socketPath could not save when it
// stopped, in words, and removes the note.
func TakeUnsavedNote(socketPath string) []string {
	path := unsavedNotePath(socketPath)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	_ = os.Remove(path)
	return strings.Split(string(data), "\n")
}
