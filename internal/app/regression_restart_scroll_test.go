package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/restartplan"
)

func TestRestartScrollAfterGrowingWindow(t *testing.T) {
	m := newNarrowOS(t, 100, 9)
	m.restart.phase = restartConfirm
	m.restart.plan.Daemon = &restartplan.Daemon{Sessions: []restartplan.Session{{Name: "work", Busy: make([]restartplan.Pane, 12)}}}
	m.renderDaemonRestart()
	m.DaemonRestartScroll(m.restart.scrollMax)
	old := m.restart.scroll
	m.Height, m.EffectiveHeight = 13, 13
	m.renderDaemonRestart()
	last := m.restart.scrollMax
	if last < 3 || old-last < 3 {
		t.Fatal("The plan needs more rows for this test.")
	}
	m.DaemonRestartScroll(-3)
	if m.restart.scroll != last-3 {
		t.Fatalf("The plan starts at %d. Expected %d.", m.restart.scroll, last-3)
	}
}
