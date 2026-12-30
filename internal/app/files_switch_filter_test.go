package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesSwitchFilter(t *testing.T) {
	for _, phase := range []string{"editing", "pending", "submitted", "other"} {
		t.Run(phase, func(t *testing.T) {
			cfg := config.DefaultConfig()
			m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 120, Height: 18}
			m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
			tab := m.filesTabCur()
			tab.two, tab.sides[1] = true, m.newFilesSide("")
			s := tab.cur()
			s.Dir = "/takes"
			s.Entries = []fileEntry{{Name: "bell.txt"}, {Name: "tide.txt"}}
			m.filesRebuild()
			m.FilesMark()
			m.FilesToggleLook()
			m.explorer.waitHost = filesWaitHost{side: s.id, host: "harbour"}
			if phase != "pending" {
				m.FilesStartPrompt(false)
				m.FilesPromptType("tide")
				if phase != "editing" {
					m.FilesPromptSubmit()
				}
			}
			if phase == "other" {
				m.FilesOtherSide()
				m.FilesStartPrompt(false)
				m.FilesPromptType("pier")
			}
			m.FederationHosts = []FederationHost{{Name: "harbour", Status: "up"}}
			m.filesMachineUp()
			if phase == "pending" {
				m.FilesStartPrompt(false)
				m.FilesPromptType("tide")
			}
			if len(s.marks) != 0 || s.host != "harbour" || !s.loading {
				t.Fatal("The new side retained the old mark or did not start loading")
			}
			fresh := fileListing{Dir: "/takes", Entries: []fileEntry{{Name: "bell.txt"}, {Name: "tide.txt"}}}
			m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fresh})
			m.QuickLookSync()
			if phase == "other" || phase == "submitted" {
				if s.filter != "" || len(s.rows) != 2 || phase == "other" && m.explorer.input != "pier" {
					t.Error("The new machine kept a submitted filter or changed the other side")
				}
				return
			}
			if m.explorer.input != "tide" || s.filter != "tide" || len(s.rows) != 1 || m.quickLook.target.name != "tide.txt" {
				t.Errorf("Editor %q, filter %q, rows %d, preview %q", m.explorer.input, s.filter, len(s.rows), m.quickLook.target.name)
			}
		})
	}
}
