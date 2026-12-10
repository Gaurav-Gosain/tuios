package tuie2e

import (
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestAppearanceChromeWithoutTheme holds [appearance.chrome] with no theme
// (discussion #2829): the mode button and the path picker take the accent
// roles from the config, not the fixed blue and purple.
//
// How this could pass wrongly: a colour could match by luck. The roles are
// colours no built-in default uses, and each check names the cell kind it
// reads: the mode button on the dock row, and the path picker's ink above it.
func TestAppearanceChromeWithoutTheme(t *testing.T) {
	accent := tuitest.Color{Kind: tuitest.ColorRGB, R: 0xff, G: 0x00, B: 0xaa}
	success := tuitest.Color{Kind: tuitest.ColorRGB, R: 0x00, G: 0xcc, B: 0x88}
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\ntheme = \"none\"\n\n[appearance.chrome]\naccent = \"#ff00aa\"\nsuccess = \"#00cc88\"\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 30, env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}})
	waitBoot(t, term)
	newWindow(t, term)

	onDock := func(s tuitest.Screen, want tuitest.Color) bool {
		y := dockRowIndex(s)
		cols, _ := s.Size()
		for x := range cols {
			if c := s.Cell(x, y); c.Bg == want || c.Fg == want {
				return true
			}
		}
		return false
	}
	above := func(s tuitest.Screen, want tuitest.Color) bool {
		cols, _ := s.Size()
		for y := range dockRowIndex(s) {
			for x := range cols {
				if s.Cell(x, y).Fg == want {
					return true
				}
			}
		}
		return false
	}

	if err := term.WaitFor(func(s tuitest.Screen) bool { return onDock(s, accent) }, uiTimeout); err != nil {
		t.Fatalf("the window mode button does not use chrome.accent #ff00aa: %v\n%s", err, term.SnapshotStyled())
	}
	enterTerminalMode(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return onDock(s, success) }, uiTimeout); err != nil {
		t.Fatalf("the terminal mode button does not use chrome.success #00cc88: %v\n%s", err, term.SnapshotStyled())
	}
	if err := term.SendKeys(tuitest.Alt(";")); err != nil {
		t.Fatalf("send alt+;: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return above(s, accent) }, uiTimeout); err != nil {
		t.Fatalf("the path picker does not use chrome.accent #ff00aa: %v\n%s", err, term.SnapshotStyled())
	}
	_ = term.WaitStable(uiTimeout)
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "path-picker-accent")
}
