package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// TestQuickLookFolderFrameBudget holds a folder in quick look to its budget.
// A listing holds up to 2000 rows (fileViewMaxEntries), read from a folder of
// any size. A frame where nothing changed makes no allocation, a move of the
// selection draws only the rows on screen, so a move in the full folder
// costs about what a move in a small one does. The selection must reach the
// panel: a move that left the frame as it was would be a walk the person
// cannot see.
//
// Both folders are timed in the same run, in short turns one after the other,
// and each keeps its fastest turn. A stall on a shared runner only adds time,
// so it slows a turn of one folder but not the fastest turn of both. A frame
// that walks every row costs about ten times as much in the full folder, and
// its fastest turn is still over the bound.
func TestQuickLookFolderFrameBudget(t *testing.T) {
	ascii, nerd, panels := chromekit.UseASCII(), overlay.UseNerdFonts(), chromekit.FramePanels()
	shipped := config.Global
	t.Cleanup(func() {
		syncOverlaySettings(&shipped)
		chromekit.SetASCII(ascii)
		overlay.SetNerdFonts(nerd)
		chromekit.SetFramePanels(panels)
	})
	open := func(n int) (*OS, []fileEntry) {
		m := keystrokeOS(t, 1, 200, 60)
		m.KeybindRegistry = config.NewKeybindRegistry(config.DefaultConfig())
		syncOverlaySettings(&m.Settings)
		entries := make([]fileEntry, n)
		for i := range entries {
			name := fmt.Sprintf("file%05d.go", i)
			entries[i] = fileEntry{Name: name, Icon: fileIconFor(name, false)}
		}
		target := quickLookTarget{path: "/src", name: "src", dir: true}
		res := &quickLookResult{target: target, kind: "dir", folder: fileListing{Entries: entries}}
		m.quickLook = quickLookState{open: true, target: target, res: res, inside: true}
		return m, entries
	}
	render := func(m *OS) string {
		content, _, _ := m.renderQuickLook()
		return content
	}

	m, entries := open(fileViewMaxEntries)
	before := render(m)
	if n := testing.AllocsPerRun(10, func() { _ = render(m) }); n > 0 {
		t.Errorf("a folder frame with nothing changed made %.0f allocations, want 0", n)
	}
	m.QuickLookLine(true)
	after := render(m)
	if after == before {
		t.Errorf("a move of the selection left the panel as it was")
	}
	if !strings.Contains(ansi.Strip(after), "file00001.go") {
		t.Errorf("the panel does not show the selected row file00001.go")
	}

	const small, turns = 200, 8
	sm, _ := open(small)
	moves := (len(entries) - 2) / turns
	bounced := 0
	turn := func(m *OS, down func() bool) time.Duration {
		start := time.Now()
		for range moves {
			m.QuickLookLine(down())
			_ = render(m)
		}
		return time.Since(start) / time.Duration(moves)
	}
	bounce := func() bool {
		bounced++
		return (bounced-1)/(small-1)%2 == 0
	}
	walk := func() bool { return true }
	base, per := time.Duration(1<<62), time.Duration(1<<62)
	for range turns {
		base = min(base, turn(sm, bounce))
		per = min(per, turn(m, walk))
	}
	for m.quickLook.dirSel < len(entries)-1 {
		m.QuickLookLine(true)
	}
	if !strings.Contains(ansi.Strip(render(m)), entries[len(entries)-1].Name) {
		t.Errorf("the panel does not show the last row after the walk")
	}
	t.Logf("one move and one frame, fastest of %d turns of %d moves: %v in a folder of %d rows, %v in one of %d", turns, moves, per, len(entries), base, small)
	if per > 3*base {
		t.Errorf("one move and one frame took %v in a folder of %d rows and %v in one of %d, want at most 3 times as long", per, len(entries), base, small)
	}
}
