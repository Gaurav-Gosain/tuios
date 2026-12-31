package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesLookHintTogglesPreview(t *testing.T) {
	m := &OS{KeybindRegistry: config.NewKeybindRegistry(config.DefaultConfig())}
	m.explorer.open = true
	m.explorer.sshChecked = true
	s := m.filesCur()
	s.Dir = "/work"
	s.Entries = []fileEntry{{Name: "a.txt"}}
	m.filesRebuild()
	for _, want := range []bool{true, false} {
		hints := m.filesHints()
		if len(hints) == 0 || hints[0].key != m.filesKey(config.ActionFilesQuickLook) {
			t.Fatal("Missing preview hint.")
		}
		hints[0].run(m)
		if m.QuickLookOpen() != want {
			t.Fatalf("Expected preview open = %t.", want)
		}
	}
}
