package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestTheConfirmDialogAlwaysShowsItsAnswers: a plugin with a report that is longer
// than an 80x24 screen keeps its title, No and Yes on the screen. A line says
// how much is out of sight, PgDn reaches the last of it, and PgDn after Down
// goes back to No.
//
// Negative control: with askPanelBody returning all the details, the dialog is
// taller than the screen and this fails.
func TestTheConfirmDialogAlwaysShowsItsAnswers(t *testing.T) {
	it := askItem("1", "crew", "w-1", "No", "Yes")
	it.Name = "web"
	var report []herdrplugin.ReportLine
	for i := range 40 {
		report = append(report, herdrplugin.ReportLine{Label: "needs", Text: fmt.Sprintf("job-%02d", i)})
	}
	it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: session.PluginApprovalAsk{
		ID: "a.b", Name: "Probe", Version: "1.0.0", Source: "/tmp/probe", Report: report, Grants: []string{"ui"},
	}}
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	m.upgradeConfirm = upgradeConfirmState{open: &it, openedAt: time.Now().Add(-time.Minute)}
	screen := func() string {
		t.Helper()
		out, _, _ := m.renderUpgradeConfirm()
		text := ansi.Strip(out)
		if n := strings.Count(text, "\n") + 1; n > m.askPanelRoom() {
			t.Fatalf("the dialog has %d rows, and %d fit:\n%s", n, m.askPanelRoom(), text)
		}
		for _, want := range []string{"Probe?", " No ", "Yes ", "Say yes only if you asked for it.", "Lines "} {
			if !strings.Contains(text, want) {
				t.Fatalf("the dialog does not show %q:\n%s", want, text)
			}
		}
		if m.upgradeConfirm.selected != 0 {
			t.Fatal("the dialog is not on No")
		}
		return text
	}

	first := screen()
	if !strings.Contains(first, "ui     Shows cells") || strings.Contains(first, "job-39") {
		t.Fatalf("the dialog does not start at its top:\n%s", first)
	}
	seen := first
	for range 12 {
		m.UpgradeConfirmKey("pgdown")
		seen += screen()
	}
	for i := range 40 {
		if !strings.Contains(seen, fmt.Sprintf("job-%02d", i)) {
			t.Errorf("PgDn never shows job-%02d", i)
		}
	}
	if !strings.Contains(seen, "“web”") {
		t.Error("PgDn never shows the last line")
	}
	m.UpgradeConfirmKey("down")
	m.UpgradeConfirmKey("pgdown")
	screen()
	for range 12 {
		m.UpgradeConfirmKey("pgup")
	}
	if got := screen(); !strings.Contains(got, "Lines 1 to") {
		t.Errorf("PgUp does not go back to the top:\n%s", got)
	}

	m.Height = 200
	if out, _, _ := m.renderUpgradeConfirm(); strings.Contains(ansi.Strip(out), "PgDn") {
		t.Error("a dialog that fits names keys that it does not need")
	}
}
