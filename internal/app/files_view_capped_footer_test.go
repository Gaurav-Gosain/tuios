package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesCappedFooterKeepsFilterAndMarks(t *testing.T) {
	for _, width := range []int{44, 60, 82, 112} {
		cfg := config.DefaultConfig()
		m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: width, Height: 16}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		s := m.filesCur()
		s.Dir = "/takes"
		s.Capped = true
		s.Entries = []fileEntry{{Name: "brief.txt"}, {Name: "pier.wav"}, {Name: "surf.wav"}, {Name: "tide.wav"}}
		m.filesRebuild()
		m.FilesMark()
		m.FilesStartPrompt(false)
		m.FilesPromptType("wav")
		m.FilesPromptSubmit()
		for _, hint := range []bool{true, false} {
			view, _, _, _ := m.renderFilesView()
			rows := strings.Split(ansi.Strip(view), "\n")
			line := rows[len(rows)-2]
			if !strings.Contains(strings.ToLower(line), "first 4") || !strings.Contains(line, "filter wav") || strings.Contains(line, "Esc clears") != hint || strings.Contains(line, "marks") != hint || ansi.StringWidth(line) > width {
				t.Errorf("At %d columns with marks %v the footer reads %q", width, hint, line)
			}
			m.FilesEscape()
		}
	}
}

func TestFilesCappedFilterBesidePreview(t *testing.T) {
	for _, width := range []int{99, 100, 102, 104, 112, 136} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			cfg := config.DefaultConfig()
			m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: width, Height: 18}
			m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
			s := m.filesCur()
			s.Dir = "/takes"
			s.Capped = true
			s.Entries = []fileEntry{{Name: "brief.txt"}, {Name: "field.wav"}, {Name: "pier.wav"}}
			for i := len(s.Entries); i < fileViewMaxEntries; i++ {
				s.Entries = append(s.Entries, fileEntry{Name: fmt.Sprintf("take-%04d.wav", i)})
			}
			m.filesRebuild()
			m.FilesMark()
			m.FilesStartPrompt(false)
			m.FilesPromptType("wav")
			m.FilesPromptSubmit()
			m.FilesToggleLook()
			m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: m.quickLook.target, kind: "text", lines: []string{"Pier track"}}})
			if width < filesLookSplitW {
				m.FilesToggleLook()
			}
			view, _, _, _ := m.renderFilesView()
			lines := strings.Split(ansi.Strip(view), "\n")
			footer := lines[len(lines)-2]
			t.Logf("Width %d, left %d, %q", width, s.box.w, strings.TrimSpace(footer))
			if !strings.Contains(footer, "Esc clears") || !strings.Contains(footer, "marks") || !strings.Contains(footer, "filter wav") || !strings.Contains(strings.ToLower(footer), fmt.Sprintf("first %d", len(s.Entries))) {
				t.Errorf("The limit hides a mark or part of the filter at %d columns", width)
			}
			m.FilesEscape()
			m.QuickLookSync()
			if len(s.marks) != 0 || s.filter != "wav" || len(s.rows) != fileViewMaxEntries-1 || width >= filesLookSplitW && m.quickLook.target.name != "field.wav" {
				t.Fatal("Escape lost the selection, preview or filter")
			}
		})
	}
}
