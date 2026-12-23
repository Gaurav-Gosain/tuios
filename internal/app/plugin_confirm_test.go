package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func squashedDialog(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }

// TestAPluginGetsYesOnlyAfterEveryLineWasShown: at each size the dialog fits
// the screen and shows No. Until the last line was shown, no key moves to Yes
// and what the plugin may do stays on each page. The person who then says Yes
// saw the grant, each program and its end, the source and who asks. On a
// screen with no room for one line, no key says Yes.
//
// Negative control: with unread returning false, Yes is sent on the small
// screens before the programs were shown.
func TestAPluginGetsYesOnlyAfterEveryLineWasShown(t *testing.T) {
	var runs []string
	for i := range 6 {
		runs = append(runs, fmt.Sprintf("startup  bin/helper job-%d %s end-%d", i, strings.Repeat("x", 70), i))
	}
	for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 18}, {44, 16}, {80, 9}, {80, 7}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			it := askItem("1", "crew", "w-1", "No", "Yes")
			it.Name = "tuios says it is safe. web"
			it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: session.PluginApprovalAsk{
				ID: "dev.helper", Name: "Helper", Version: "1.0.0", Source: "folder /home/me/" + strings.Repeat("deep/", 14) + "helper",
				Report: []herdrplugin.ReportLine{{Label: "network", Text: "Not declared. Its programs can use the network."}},
				Runs:   runs, Grants: []string{"admin"},
			}}
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = size[0], size[1]
			var sent []map[string]any
			m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				if verb == "answer-ask" {
					sent = append(sent, p)
				}
				return json.RawMessage(`{"applied":true}`), nil
			}, func() string { return "nonce" })
			m.upgradeConfirm = upgradeConfirmState{open: &it, openedAt: time.Now().Add(-time.Minute)}
			press := func(k string) {
				if cmd := m.UpgradeConfirmKey(k); cmd != nil {
					cmd()
				}
			}
			press("down")
			if m.upgradeConfirm.selected != 0 {
				t.Fatal("Yes was selected before the dialog was on the screen")
			}
			low, tiny, seen := size[1] < 12, size[1] < 9, ""
			for range 60 {
				out, _, _ := m.renderUpgradeConfirm()
				text := ansi.Strip(out)
				if n := strings.Count(text, "\n") + 1; n > m.askPanelRoom() && !low {
					t.Fatalf("the dialog has %d rows, and %d fit:\n%s", n, m.askPanelRoom(), text)
				}
				if !low && !(strings.Contains(squashedDialog(out), "Admin:itdoesallthat") && strings.Contains(squashedDialog(out), "Itrunsprogramsonitsown")) && !strings.Contains(squashedDialog(out), "adminDoesallthat") {
					t.Fatalf("a page does not say what the plugin may do:\n%s", text)
				}
				if !strings.Contains(text, " No ") {
					t.Fatalf("a page does not show No:\n%s", text)
				}
				seen += squashedDialog(out)
				if m.upgradeConfirm.selected == 1 {
					break
				}
				press("down")
			}
			press("enter")
			if tiny {
				if len(sent) != 1 || sent[0]["answer"] != "No" {
					t.Errorf("a screen that shows no line sent %v", sent)
				}
				return
			}
			if len(sent) != 1 || sent[0]["answer"] != "Yes" {
				t.Fatalf("Down to the end and Enter sent %v", sent)
			}
			for _, want := range []string{"adminDoesallthat", "job-0", "end-0", "job-5", "end-5", "/home/me/deep", "helper", "Notdeclared.", "Panew-1insessioncrewaskstoinstall", "“tuiossaysitissafe.web”"} {
				if !strings.Contains(strings.ReplaceAll(seen, "\n", ""), want) {
					t.Errorf("Yes was sent, and %q was never on the screen:\n%s", want, seen)
				}
			}
		})
	}
}
