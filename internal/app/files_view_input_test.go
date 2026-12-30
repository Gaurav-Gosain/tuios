package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesPromptAlwaysShowsTheEnd(t *testing.T) {
	for _, w := range []int{72, 110} {
		cfg := config.DefaultConfig()
		m := &OS{UserConfig: cfg, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: w, Height: 24}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		s := m.filesCur()
		s.Dir = "/studio"
		s.Entries = []fileEntry{{Name: strings.Repeat("山", 40) + ".csv"}}
		m.filesRebuild()
		if w == 110 {
			tab := m.filesTabCur()
			tab.two, tab.sides[1] = true, m.newFilesSide("")
			tab.sides[1].Dir = "/mixes"
		}
		for _, prompt := range []filesPrompt{filesPromptGoTo, filesPromptNew, filesPromptCopy, filesPromptMove, filesPromptRename, filesPromptFilter} {
			if prompt == filesPromptRename {
				m.FilesRename()
			} else {
				m.explorer.prompt, m.explorer.input = prompt, strings.Repeat("山", 40)
			}
			m.FilesPromptType("-west")
			view, _, _, _ := m.renderFilesView()
			if !strings.Contains(ansi.Strip(view), "-west▏") {
				t.Errorf("At width %d prompt %d lost the end", w, prompt)
			}
			m.FilesPromptCancel()
		}
	}
}
