package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type fakeBridge struct{ trees []a11y.Tree }

func (f *fakeBridge) Publish(t a11y.Tree) { f.trees = append(f.trees, t) }
func (f *fakeBridge) Close()              {}

// TestA11yDockLeavesMessagesToTheBridge: with the bridge on, a message is
// spoken by the bridge only. The dock row does not change to show it or a
// mode legend, so a reader of the terminal does not read it again.
// Negative control: drop the m.a11y check from renderDockString.
func TestA11yDockLeavesMessagesToTheBridge(t *testing.T) {
	m := notifTestOS(t, 120)
	m.Windows[0].CopyMode = &terminal.CopyMode{Active: true, State: terminal.CopyModeNormal}
	b := &fakeBridge{}
	m.a11y = b
	before, _ := m.renderDockString()
	m.ShowNotification("Terminal mode", "info", m.Settings.NotificationDuration)
	after, _ := m.renderDockString()
	if plain := stripANSIForTrace(after); strings.Contains(plain, "Terminal mode") || strings.Contains(plain, "hjkl") {
		t.Fatalf("the dock shows chrome the bridge speaks: %q", plain)
	}
	if stripANSIForTrace(before) != stripANSIForTrace(after) {
		t.Fatalf("the dock row changed for a message:\n%q\n%q", stripANSIForTrace(before), stripANSIForTrace(after))
	}
	m.publishA11y()
	if got := b.trees[len(b.trees)-1].Say; !slices.Equal(got, []string{"Terminal mode"}) {
		t.Fatalf("the bridge says %q", got)
	}
}
