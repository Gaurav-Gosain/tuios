package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesFilterAfterClearingMarks(t *testing.T) {
	for _, filter := range []string{"harbour-take-east", "harbour-take-west", "朝の港の録音-東", "朝の港の録音-西"} {
		t.Run(filter, func(t *testing.T) {
			cfg := config.DefaultConfig()
			m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 100, Height: 16}
			m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
			s := m.filesCur()
			s.Dir = "/takes"
			s.Capped = true
			name := filter + ".txt"
			s.Entries = []fileEntry{{Name: "00-notes.txt"}, {Name: name}}
			for i := len(s.Entries); i < fileViewMaxEntries; i++ {
				s.Entries = append(s.Entries, fileEntry{Name: fmt.Sprintf("take-%04d.txt", i)})
			}
			m.filesRebuild()
			m.FilesMark()
			m.FilesStartPrompt(false)
			m.FilesPromptType(filter)
			m.FilesPromptSubmit()
			m.FilesToggleLook()
			m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: m.quickLook.target, kind: "text", lines: []string{"Low tide"}}})
			for _, marked := range []bool{true, false} {
				view, _, _, _ := m.renderFilesView()
				lines := strings.Split(ansi.Strip(view), "\n")
				footer := strings.TrimSpace(ansi.Cut(lines[len(lines)-2], 0, s.box.w))
				t.Logf("Marked %v, %q", marked, footer)
				if !strings.Contains(footer, "First 2000") || strings.Contains(footer, "Esc clears") != marked {
					t.Errorf("The listing limit or mark hint is incorrect")
				}
				if !marked && !strings.Contains(footer, "filter "+filter) {
					t.Errorf("The footer cuts off %q after Escape", filter)
				}
				if s.filter != filter || len(s.rows) != 1 || s.marked("00-notes.txt") != marked || m.quickLook.target.name != name {
					t.Fatal("The selection, filter, mark or preview changed")
				}
				m.FilesEscape()
				m.QuickLookSync()
			}
			if s.filter != "" || len(s.rows) != fileViewMaxEntries || m.quickLook.target.name != name {
				t.Fatal("The second Escape must clear only the filter")
			}
		})
	}
}
