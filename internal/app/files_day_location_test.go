package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesDayPreviewFolder(t *testing.T) {
	cfg := config.DefaultConfig()
	m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 99, Height: 16, filesMachineHintDone: true}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	tab := m.filesTabCur()
	tab.two, tab.sides[1] = true, m.newFilesSide("")
	for i, dir := range []string{"/studio/takes", "/studio/mixes"} {
		s := tab.sides[i]
		s.Dir = dir
		s.Entries = []fileEntry{{Name: "bay.wav"}}
		m.filesRebuildSide(s)
	}
	m.FilesToggleLook()
	for _, dir := range []string{"/studio/takes", "/studio/mixes"} {
		m.QuickLookSync()
		m.renderFilesView()
		title := ansi.Strip(m.filesLookHeader(m.overlayUI(), 99))
		if m.filesCur().box.w != 0 || m.quickLook.target.path != dir+"/bay.wav" || !strings.Contains(title, dir+"/bay.wav") {
			t.Errorf("Folder %q has no visible list. Title %q", dir, title)
		}
		m.FilesOtherSide()
	}
	m.Width = 112
	m.QuickLookSync()
	m.renderFilesView()
	if title := ansi.Strip(m.filesLookHeader(m.overlayUI(), 55)); strings.Contains(title, "/studio/") || !strings.Contains(title, "bay.wav") {
		t.Errorf("The split already shows the folder. Title %q", title)
	}
}
