package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesWaitPreview(t *testing.T) {
	for _, side := range []string{"focused", "other"} {
		t.Run(side, func(t *testing.T) {
			cfg := config.DefaultConfig()
			m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 120, Height: 18}
			m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
			tab := m.filesTabCur()
			tab.two, tab.sides[1] = true, m.newFilesSide("")
			s := tab.cur()
			s.Dir = "/studio"
			s.Entries = []fileEntry{{Name: "tide.txt"}}
			m.filesRebuild()
			m.FilesToggleLook()
			old := &quickLookResult{target: m.quickLook.target, kind: "text", lines: []string{"Low tide"}}
			m.applyQuickLook(quickLookMsg{res: old})
			if side == "other" {
				s = tab.sides[1]
			}
			m.explorer.waitHost = filesWaitHost{side: s.id, host: "harbour"}
			m.FederationHosts = []FederationHost{{Name: "harbour", Status: "up"}}
			m.filesMachineUp()
			if !s.loading || s.host != "harbour" || len(s.rows) != 0 {
				t.Fatal("Expected the new listing to be pending")
			}
			if side == "other" {
				if !m.QuickLookOpen() || m.quickLook.res != old {
					t.Error("The other side closed the current preview")
				}
				return
			}
			if m.QuickLookOpen() || m.quickLook.res != nil || m.quickLook.target.name != "" || !m.explorer.look {
				t.Error("The empty side still shows the previous file")
			}
			m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: "/studio", Entries: []fileEntry{{Name: "pier.txt"}}}})
			m.QuickLookSync()
			if !m.QuickLookOpen() || m.quickLook.target.name != "pier.txt" || m.quickLook.target.host != "harbour" {
				t.Error("The preview did not follow the new listing")
			}
		})
	}
}
