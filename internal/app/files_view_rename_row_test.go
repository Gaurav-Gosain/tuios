package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesRenameKeepsTheNewRowVisible(t *testing.T) {
	m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig(), Width: 80, Height: 18}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	s := m.filesCur()
	s.Dir = "/studio"
	s.Entries = []fileEntry{{Name: "pier.wav"}, {Name: "tide.wav"}}
	m.filesRebuild()
	m.FilesRename()
	m.FilesPromptType(".bak")
	m.renderFilesView()
	m.putFilesHits(1)
	m.FilesClick(5, s.rowsTop+1)
	m.FilesDragRelease(5, s.rowsTop+1, false)
	if s.cursor != 1 || !m.FilesViewPrompt() {
		t.Fatal("The click did not move the cursor during rename")
	}
	view, _, _, _ := m.renderFilesView()
	plain := ansi.Strip(view)
	if !strings.Contains(plain, "tide.wav") || strings.Contains(plain, "enter keeps it") || !strings.Contains(plain, ".bak▏") {
		t.Errorf("The new row must show its own name. Keep the draft visible without promising a rename.\n%s", plain)
	}
	m.FilesMove(-1)
	view, top, _, _ := m.renderFilesView()
	row := strings.Split(ansi.Strip(view), "\n")[s.rowsTop-top]
	if !strings.Contains(row, "pier.wav.bak▏") {
		t.Errorf("The draft did not return to its row: %q", row)
	}
	m.FilesPromptCancel()
}
