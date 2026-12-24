package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSimpleProfileAsksAboutOverrides: the config file sets dock.right, which
// hides the Simple dock buttons. Turning Simple controls on in Settings asks
// about the key. "Use the Simple values" takes the key out of the file, keeps
// the comment and the other keys, and the dock shows its buttons.
//
// Negative control: make SetProfile call writeProfile for Simple too, as main
// did. No dialog comes up, the file keeps dock.right, and the dock has no
// buttons.
func TestSimpleProfileAsksAboutOverrides(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "# my dock\n[dock]\ncenter = [\"windows\"]\nright = [\"clock\"]\n")
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)
	simpleShot(t, term, "simple-overrides-before")

	if err := term.SendKeys(","); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	waitSettingsOpen(t, term)
	if err := term.SendKeys("/", "simple controls"); err != nil {
		t.Fatalf("search: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		row := selectedSettingsRow(s, "Simple controls")
		return row != "" && strings.Contains(row, "off")
	}, uiTimeout); err != nil {
		t.Fatalf("the search did not find Simple controls, off: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return screenHas(s, "Use the Simple values?", "The right side of the dock (dock.right)", "Keep my settings")
	}, uiTimeout); err != nil {
		t.Fatalf("no dialog listed dock.right: %v\n%s\nconfig:\n%s", err, term.Snapshot(), configText(t, base))
	}
	if screenHas(term.Screen(), "dock.center") {
		t.Fatalf("the dialog lists dock.center, which the Simple profile does not set:\n%s", term.Snapshot())
	}
	simpleShot(t, term, "simple-overrides-dialog")
	dialogReady(t)
	if err := term.SendKeys(tuitest.Up, tuitest.Enter); err != nil {
		t.Fatalf("enter: %v", err)
	}
	waitConfig(t, base, "profile = \"simple\"")
	waitConfigLacks(t, base, "right =")
	cfg := configText(t, base)
	for _, kept := range []string{"# my dock", "center = [\"windows\"]"} {
		if !strings.Contains(cfg, kept) {
			t.Fatalf("the config lost %q:\n%s", kept, cfg)
		}
	}
	if err := term.SendKeys(tuitest.Esc, tuitest.Esc); err != nil {
		t.Fatalf("close settings: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		_, rows := s.Size()
		last := s.Line(rows - 1)
		return strings.Contains(last, "Menu") && strings.Contains(last, "Split") && !settingsOpen(s)
	}, uiTimeout); err != nil {
		t.Fatalf("the Simple dock buttons never came up: %v\n%s", err, term.Snapshot())
	}
	if !screenHas(term.Screen(), "removed 1 setting") {
		t.Logf("the notification was not on screen at the check:\n%s", term.Snapshot())
	}
	simpleShot(t, term, "simple-overrides-after")
}
