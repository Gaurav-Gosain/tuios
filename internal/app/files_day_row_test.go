package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesDayRowNames(t *testing.T) {
	for _, ratio := range []int{50, 68} {
		m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig(), Width: 112, Height: 16, filesMachineHintDone: true}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		tab := m.filesTabCur()
		tab.two, tab.ratio, tab.focus, tab.sides[1] = true, ratio, 1, m.newFilesSide("")
		s := tab.cur()
		s.Dir = "/mixes"
		head := strings.Repeat("港の朝", 12)
		for _, tail := range []string{"東.wav", "西.wav"} {
			s.Entries = append(s.Entries, fileEntry{Name: head + tail})
			s.infos = append(s.infos, session.FileInfo{Name: head + tail, Kind: "file", Size: 86016})
		}
		m.filesRebuild()
		m.FilesMark()
		view, top, _, _ := m.renderFilesView()
		lines := strings.Split(ansi.Strip(view), "\n")
		for i, tail := range []string{"東.wav", "西.wav"} {
			row := ansi.Cut(lines[s.rowsTop-top+i], s.box.x, s.box.x+s.box.w)
			if !strings.Contains(row, "港") || !strings.Contains(row, tail) || strings.Contains(row, "▌") != (i == 0) || i == 1 && !strings.Contains(row, "84 KiB") {
				t.Errorf("Width %d, want %q in %q", s.box.w, tail, row)
			}
		}
		if !s.marked(head+"東.wav") || s.cursor != 1 {
			t.Error("The mark or selection moved")
		}
	}
}
