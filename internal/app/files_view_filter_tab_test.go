package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesFilterEditsTheFocusedTab(t *testing.T) {
	m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig(), Width: 104, Height: 18}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	a, b := m.filesCur(), m.newFilesSide("")
	next := &filesTab{}
	next.sides[0] = b
	m.explorer.tabs = append(m.explorer.tabs, next)
	a.Dir, b.Dir = "/takes", "/notes"
	b.filter = "tx"
	for _, s := range []*filesSide{a, b} {
		s.Entries = []fileEntry{{Name: "bay.wav"}, {Name: "brief.txt"}}
		m.filesRebuildSide(s)
	}
	m.FilesStartPrompt(false)
	m.FilesPromptType("wa")
	m.FilesGoTab(1)
	view, _, _, _ := m.renderFilesView()
	if !strings.Contains(ansi.Strip(view), "/ tx▏") {
		t.Errorf("The filter line must match the visible rows.\n%s", ansi.Strip(view))
	}
	m.FilesPromptType("t")
	if b.filter != "txt" || len(b.rows) != 1 || b.Entries[b.rows[0]].Name != "brief.txt" {
		t.Errorf("Typing on the second tab produced %q and %d rows", b.filter, len(b.rows))
	}
	m.FilesGoTab(0)
	m.FilesPromptType("v")
	m.FilesPromptSubmit()
	if a.filter != "wav" || b.filter != "txt" {
		t.Errorf("Expected independent filters, got %q and %q", a.filter, b.filter)
	}
}
