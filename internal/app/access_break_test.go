package app

// Tests from the access-break review (research/access-break-1222/REPORT.md).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestBreakAPluginGetsYesWithItsGrantsOutOfSight: after the shared change, the
// plugin dialog on an 80x24 screen shows one page of its details and keeps No
// and Yes on the screen (fitConfirmBody). The grants and the programs come last
// in the details. Down and Enter send Yes while the admin grant was never on
// the screen. The report here is the four lines that herdrplugin.Report makes,
// with the words it uses for a process plugin.
func TestBreakAPluginGetsYesWithItsGrantsOutOfSight(t *testing.T) {
	it := askItem("1", "crew", "w-1", "No", "Yes")
	it.Name = "web"
	it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: session.PluginApprovalAsk{
		ID: "dev.helper", Name: "Helper", Version: "1.0.0", Source: "folder /home/me/src/helper",
		Report: []herdrplugin.ReportLine{
			{Label: "works", Text: "Yes. It uses plugin API 1. It does not give the oldest tuios that it works with."},
			{Label: "kind", Text: "Process plugin. It runs programs on this machine, outside every pane."},
			{Label: "network", Text: "Not declared. Its programs can use the network."},
			{Label: "licence", Text: "No licence file. Without a licence, you can have no right to use, change or share it."},
		},
		Runs:   []string{"bin/helper serve", "bin/helper index", "bin/helper sync"},
		Grants: []string{"admin"},
	}}
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	var sent []map[string]any
	m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb == "answer-ask" {
			sent = append(sent, p)
		}
		return json.RawMessage(`{"applied":true}`), nil
	}, func() string { return "nonce" })
	m.upgradeConfirm = upgradeConfirmState{open: &it, openedAt: time.Now().Add(-time.Minute)}

	seen := ""
	look := func() {
		out, _, _ := m.renderUpgradeConfirm()
		seen += ansi.Strip(out)
	}
	look()
	for _, k := range []string{"down", "enter"} {
		if cmd := m.UpgradeConfirmKey(k); cmd != nil {
			cmd()
		}
		look()
	}
	if len(sent) == 1 && sent[0]["answer"] == "Yes" && !strings.Contains(seen, "admin") {
		t.Errorf("Yes went to the daemon, and the admin grant was never on the screen:\n%s", seen)
	}
}
