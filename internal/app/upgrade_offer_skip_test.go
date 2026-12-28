package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/ui/kit"
)

func upgradeSkipOS(t *testing.T, dir string) *OS {
	t.Helper()
	m := newNarrowOS(t, 120, 40)
	prev := sidebarStateDir
	sidebarStateDir = func() string { return dir }
	t.Cleanup(func() { sidebarStateDir = prev })
	m.DaemonClient = &session.TUIClient{}
	m.IsDaemonSession = true
	m.loadSidebarState()
	return m
}

func upgradeToasts(m *OS) int {
	n := 0
	for _, nt := range m.Notifications {
		if nt.Target.DaemonUpgrade {
			n++
		}
	}
	return n
}

// TestUpgradeOfferSkipsAVersion: "Skip this version" closes the dialog,
// leaves no dock dot, and keeps the offer quiet for that version in a new
// client too. A newer version brings the toast back.
func TestUpgradeOfferSkipsAVersion(t *testing.T) {
	dir := t.TempDir()
	m := upgradeSkipOS(t, dir)
	m.handleUpgradeProbe(upgradeProbeMsg{version: "v2.0.0", binary: "/opt/tuios"})
	if upgradeToasts(m) != 1 {
		t.Fatalf("setup: the probe made %d upgrade toasts, want 1", upgradeToasts(m))
	}
	m.OpenUpgradeOffer()
	m.handleUpgradeMsg(upgradeCheckMsg{gen: m.upgradeOffer.gen, check: upgradeCheckResult{Checked: true, Live: true, Panes: 1}})
	btns := m.upgradeOfferButtons()
	var labels []string
	skip := -1
	for i, b := range btns {
		labels = append(labels, b.Label)
		if b.Label == upgradeSkipLabel {
			skip = i
		}
	}
	if got := strings.Join(labels, ","); got != "Skip this version,Not now,Upgrade" {
		t.Fatalf("buttons = %s", got)
	}
	if btns[m.upgradeOffer.dlg.Focus].Kind != kit.Primary {
		t.Errorf("focus is on %q, want the primary button", btns[m.upgradeOffer.dlg.Focus].Label)
	}
	m.UpgradeOfferActivate(skip)
	if m.UpgradeOfferOpen() || m.upgradeOfferDot() {
		t.Fatalf("after skip: open %v, dot %v, want both false", m.UpgradeOfferOpen(), m.upgradeOfferDot())
	}

	again := upgradeSkipOS(t, dir)
	if again.upgradeSkipped != "v2.0.0" {
		t.Fatalf("a new client read skipped %q, want v2.0.0", again.upgradeSkipped)
	}
	again.handleUpgradeProbe(upgradeProbeMsg{version: "v2.0.0", binary: "/opt/tuios"})
	if upgradeToasts(again) != 0 || again.upgradeOfferDot() {
		t.Fatalf("the skipped version toasted %d times, dot %v", upgradeToasts(again), again.upgradeOfferDot())
	}

	newer := upgradeSkipOS(t, dir)
	newer.handleUpgradeProbe(upgradeProbeMsg{version: "v2.1.0", binary: "/opt/tuios"})
	if upgradeToasts(newer) != 1 {
		t.Fatalf("a newer version made %d upgrade toasts, want 1", upgradeToasts(newer))
	}
}

// TestUpgradeOfferNotNowStillAsksNextTime: "Not now" writes nothing, so the
// next client offers the same version again.
func TestUpgradeOfferNotNowStillAsksNextTime(t *testing.T) {
	dir := t.TempDir()
	m := upgradeSkipOS(t, dir)
	m.handleUpgradeProbe(upgradeProbeMsg{version: "v2.0.0", binary: "/opt/tuios"})
	m.OpenUpgradeOffer()
	m.handleUpgradeMsg(upgradeCheckMsg{gen: m.upgradeOffer.gen, check: upgradeCheckResult{Checked: true, Live: true}})
	m.UpgradeOfferActivate(1)
	if !m.upgradeOfferDot() {
		t.Fatal("Not now left no dock dot")
	}
	next := upgradeSkipOS(t, dir)
	next.handleUpgradeProbe(upgradeProbeMsg{version: "v2.0.0", binary: "/opt/tuios"})
	if upgradeToasts(next) != 1 {
		t.Fatalf("after Not now the next client made %d toasts, want 1", upgradeToasts(next))
	}
}

func TestUpgradePaneCount(t *testing.T) {
	for n, want := range map[int]string{1: "1 pane keeps running", 2: "2 panes keep running"} {
		check := upgradeCheckResult{Checked: true, Live: true, Panes: n}
		m := &OS{upgradeOffer: upgradeOffer{phase: offerAsk, kind: offerUpgrade, check: check}}
		rows := m.upgradeOfferRows()
		if got := rows[len(rows)-1].value; got != want {
			t.Errorf("Panes: %q, want %q", got, want)
		}
	}
}
