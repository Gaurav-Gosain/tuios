package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesRefreshHeader(t *testing.T) {
	for _, host := range []string{"studio", "harbour", "north-harbour-studio-archive"} {
		t.Run(host, func(t *testing.T) {
			cfg := config.DefaultConfig()
			m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 100, Height: 16}
			m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
			s := m.filesCur()
			s.host = host
			s.Dir = "/takes"
			s.Entries = []fileEntry{{Name: "tide.txt"}}
			m.filesRebuild()
			m.FilesToggleLook()
			m.filesReadSide(s, s.Dir, "")
			msg := filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: s.Dir, Err: "Read failed. Try again."}}
			m.HandleFilesList(msg)
			m.QuickLookSync()
			view, _, _, _ := m.renderFilesView()
			header := ansi.Cut(strings.Split(ansi.Strip(view), "\n")[2], 0, s.box.w)
			t.Logf("Header %q", header)
			if !strings.Contains(header, "Read failed.") || strings.Contains(header, "link") && !strings.Contains(header, "linked") {
				t.Error("The error overlaps the machine label")
			}
			if len(host) < 10 && !strings.Contains(header, msg.l.Err) {
				t.Error("The header has room for the retry instruction")
			}
			if !m.quickLook.open || m.quickLook.target.name != "tide.txt" || len(s.rows) != 1 {
				t.Error("A failed refresh lost the selection")
			}
		})
	}
}
