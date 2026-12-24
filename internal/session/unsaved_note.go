package session

import (
	"os"
	"slices"
	"strings"
)

func unsavedNotePath(socketPath string) string { return socketPath + ".unsaved" }

type storeFile struct {
	file *fileSaver
	path string
	what string
}

func (d *Daemon) storeFiles() []storeFile {
	return []storeFile{
		{&d.access.file, accessPath(), "the saved access"},
		{&d.access.allowed, accessPath() + ".allowed", "the saved access"},
		{&d.attention.file, attentionPath(), "the Inbox"},
		{&d.outbox.file, outboxPath(), "the mail for other machines"},
		{&d.agents.deliveries.file, deliveriesPath(), "the mail receipts"},
		{&d.dispatch.file, dispatchPath(), "the task queue"},
		{&d.conversations.file, conversationsPath(), "the ended conversations"},
		{&d.reviewNotes.file, reviewNotesPath(), "the review notes"},
	}
}

func (d *Daemon) unsavedAtStop(sessions []*Session) []string {
	var out []string
	for _, sess := range sessions {
		if sess.saveFailed.Load() {
			out = append(out, "session "+sess.Name())
		}
	}
	slices.Sort(out)
	for _, f := range d.storeFiles() {
		if f.file.pending() && !slices.Contains(out, f.what) {
			out = append(out, f.what)
		}
	}
	if d.log.unsaved() {
		out = append(out, messageLogWhat)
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
