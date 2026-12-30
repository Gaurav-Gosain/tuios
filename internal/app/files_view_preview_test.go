package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesPreviewDropsMissingRowsAndRejoins(t *testing.T) {
	cfg := config.DefaultConfig()
	m := &OS{UserConfig: cfg, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 120, Height: 24}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	s := m.filesCur()
	s.Dir = "/studio"
	s.Entries = []fileEntry{{Name: "tide.txt"}}
	m.filesRebuild()
	m.FilesToggleLook()
	old := quickLookMsg{res: &quickLookResult{target: m.quickLook.target, kind: "text", lines: []string{"Today at the pier"}}}
	m.FilesStartPrompt(false)
	m.FilesPromptType("coast")
	m.QuickLookSync()
	if cmd := m.applyQuickLook(old); cmd != nil {
		t.Error("A late reply started another read with no selection")
	}
	if m.quickLook.res != nil || m.quickLook.target.path != "" {
		t.Error("No rows, but the old file is still in quick look")
	}
	m.FilesPromptCancel()
	if cmd := m.QuickLookSync(); cmd == nil || m.quickLook.target.name != "tide.txt" {
		t.Error("Quick look did not follow the restored row")
	}
}

func TestFilesPromptGetsRoomOverQuickLook(t *testing.T) {
	for _, w := range []int{80, 120} {
		cfg := config.DefaultConfig()
		m := &OS{UserConfig: cfg, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: w, Height: 24}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		s := m.filesCur()
		s.Dir = "/studio"
		s.Entries = []fileEntry{{Name: "tide.txt"}}
		m.filesRebuild()
		m.FilesToggleLook()
		if w == 120 {
			m.QuickLookFullSize()
		}
		m.FilesRename()
		m.FilesPromptType(".new")
		m.QuickLookSync()
		content, _, _, _ := m.renderFilesView()
		if !strings.Contains(ansi.Strip(content), "tide.txt.new▏") || m.quickLook.open && (m.quickLook.full || w < filesLookSplitW) {
			t.Errorf("At %d columns the preview covers the rename", w)
		}
		m.FilesPromptCancel()
		m.QuickLookSync()
		if !m.QuickLookOpen() {
			t.Error("The preview did not return")
		}
	}
}
