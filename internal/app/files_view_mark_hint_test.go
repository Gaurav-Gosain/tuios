package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesHiddenMarkExplainsEscape(t *testing.T) {
	m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig(), Width: 80, Height: 18}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	s := m.filesCur()
	s.Dir = "/studio"
	s.Entries = []fileEntry{{Name: "brief.txt"}, {Name: "tide.wav"}}
	m.filesRebuild()
	m.FilesMark()
	m.FilesStartPrompt(false)
	m.FilesPromptType("wav")
	m.FilesPromptSubmit()
	if m.FilesCopy(false) != nil || m.FilesViewPrompt() || !s.marked("brief.txt") {
		t.Fatal("Copy must leave the hidden selection alone")
	}
	view, _, _, _ := m.renderFilesView()
	line := ansi.Strip(view)
	if !strings.Contains(line, "Esc") || !strings.Contains(line, "marks") || !strings.Contains(line, "filter wav") {
		t.Errorf("The status line must explain how to clear hidden marks.\n%s", line)
	}
	m.FilesEscape()
	view, _, _, _ = m.renderFilesView()
	if strings.Contains(ansi.Strip(view), "marks") || s.filter != "wav" || len(s.marks) != 0 {
		t.Fatal("Escape must clear only the marks and their hint")
	}
	if m.FilesCopy(false) != nil || !m.FilesViewPrompt() {
		t.Fatal("Copy must ask for a destination after Escape")
	}
	m.FilesPromptCancel()
}

func TestEmptyFilesHints(t *testing.T) {
	m := filesPageModel(60, 20)
	s := m.filesCur()
	s.Dir = "/studio"
	m.filesRebuild()
	view, _, _, _ := m.renderFilesView()
	plain := ansi.Strip(view)
	if !strings.Contains(plain, "parent") || !strings.Contains(plain, "go to") || strings.Contains(plain, "look") || strings.Contains(plain, "mark") {
		t.Fatal(plain)
	}
	s.Entries = []fileEntry{{Name: "brief.txt"}}
	m.filesRebuild()
	view, _, _, _ = m.renderFilesView()
	if !strings.Contains(ansi.Strip(view), "look") {
		t.Fatal(ansi.Strip(view))
	}
}
