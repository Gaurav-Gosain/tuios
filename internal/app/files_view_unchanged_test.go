package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesUneditedRenameDoesNothing(t *testing.T) {
	for _, name := range []string{" field.wav", "field.wav ", "\u00a0field.wav", "field take.wav"} {
		m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig()}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		s := m.filesCur()
		s.Dir = "/studio"
		s.Entries = []fileEntry{{Name: name}}
		m.filesRebuildSide(s)
		m.FilesRename()
		if !m.FilesViewPrompt() || m.explorer.input != name {
			t.Fatalf("The prompt must start with %q", name)
		}
		if m.FilesPromptSubmit() != nil {
			t.Errorf("Enter requested a rename for the unchanged name %q", name)
		}
		if m.FilesViewPrompt() || len(m.Notifications) != 0 {
			t.Errorf("Enter must close the prompt quietly for %q", name)
		}
	}
}
