package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestCopiesPanelKeepsBothHosts(t *testing.T) {
	pal := theme.UIPtr()
	row := session.TransferRow{Name: "photos.tar", State: "running", Size: 60 << 20, Done: 6 << 20, Rate: 2 << 20, ETAms: 27000}
	row.Src.Host = "workshop"
	row.Dst.Host = "build"
	for _, w := range []int{56, 72, 74, 76, 80, 86} {
		line := ansi.Strip(transferPanelRow(row, true, pal.Panel, pal, w))
		if ansi.StringWidth(line) != w || !strings.Contains(line, "workshop -> build") || !strings.Contains(line, "10%") || !strings.Contains(line, "2 MiB/s") || (w == 86 && !strings.Contains(line, "[--------]")) {
			t.Errorf("width %d: %q", w, line)
		}
	}
}

func TestCopyDialogProtectedPath(t *testing.T) {
	row := session.TransferRow{Conflicts: []session.ConflictItem{{Path: "/work/a  b/file ", Protected: true, Existing: true}}}
	lines := conflictLines(row)
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "Replace") || lines[1] != `"/work/a  b/file "` {
		t.Fatalf("question: %q", lines)
	}
}
