package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The person's client that draws from verbs (guios) gets what the native
// plugins ask and show through the plugin-ui event, and a presence that says
// it shows dialogs counts as a client for a pane's plugin change
// (internal/session/plugin_ui.go, verb_presence.go).
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Plugin UI for a client
// without an attach").

type pluginUILine struct {
	Type     string `json:"type"`
	PluginUI *struct {
		Asks []struct {
			ID     string   `json:"id"`
			Trust  string   `json:"trust"`
			Grants []string `json:"grants"`
		} `json:"asks"`
		Cells []json.RawMessage `json:"cells"`
	} `json:"plugin_ui"`
}

func readPluginUI(t *testing.T, c *verbConn, within time.Duration) (*pluginUILine, string) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(within))
	for {
		line, err := c.br.ReadBytes('\n')
		if err != nil {
			return nil, ""
		}
		var ev pluginUILine
		if json.Unmarshal(line, &ev) == nil && ev.Type == "plugin-ui" {
			return &ev, string(line)
		}
	}
}

// TestPluginUIEventForThePersonsClient: a subscription to plugin-ui from
// outside every pane gets the plugin that waits for approval at once, with
// its trust hash and grants. The same subscription from a pane gets nothing.
// After the person allows the plugin, the next event lists no plugin.
func TestPluginUIEventForThePersonsClient(t *testing.T) {
	base := t.TempDir()
	ids := approvalSession(t, base, 1)
	approvalPlugin(t, base, "e2e.ask", "Ask probe", `"ui"`, "sleep 60\n")
	art := artifactDir(t)

	c := dialVerbs(t, hubSocket(base))
	if _, code := c.call("subscribe", map[string]any{"types": []string{"plugin-ui"}}); code != "" {
		t.Fatalf("subscribe plugin-ui: %s", code)
	}
	ev, raw := readPluginUI(t, c, 10*time.Second)
	_ = os.WriteFile(filepath.Join(art, "first-state.json"), []byte(raw), 0o644)
	if ev == nil || ev.PluginUI == nil {
		t.Fatalf("ASSERTION: a subscription to plugin-ui got no state at once")
	}
	trust := pluginTrust(t, base, "e2e.ask")
	if len(ev.PluginUI.Asks) != 1 || ev.PluginUI.Asks[0].ID != "e2e.ask" || ev.PluginUI.Asks[0].Trust != trust ||
		strings.Join(ev.PluginUI.Asks[0].Grants, ",") != "ui" {
		t.Fatalf("ASSERTION: the first state does not list e2e.ask with trust %s and grant ui:\n%s", trust, raw)
	}

	out := filepath.Join(t.TempDir(), "pane-sub")
	line := "'" + tuiosBin + "' subscribe --types plugin-ui >'" + out + ".out' 2>&1 & sleep 4; kill %1; echo done >'" + out + ".code'\n"
	if res, err := tuiosCLI(t, base, "send-text", "-s", "work", "-w", ids[0], line); err != nil {
		t.Fatalf("send-text: %v\n%s", err, res)
	}
	waitUntil(t, "the pane's subscribe ends", 15*time.Second, func() (bool, string) {
		_, err := os.Stat(out + ".code")
		return err == nil, strings.Join(mustScrollback(t, base, "work", ids[0]), "\n")
	})
	if _, err := os.Stat(out + ".code"); err != nil {
		t.Fatalf("the pane's subscribe never ended:\n%s", strings.Join(mustScrollback(t, base, "work", ids[0]), "\n"))
	}
	paneGot, _ := os.ReadFile(out + ".out")
	_ = os.WriteFile(filepath.Join(art, "pane-subscribe.txt"), paneGot, 0o644)
	if !strings.Contains(string(paneGot), "subscribed") {
		t.Fatalf("the pane's subscribe did not start:\n%s", paneGot)
	}
	if strings.Contains(string(paneGot), "e2e.ask") || strings.Contains(string(paneGot), "plugin_ui") {
		t.Fatalf("ASSERTION: a pane's subscription got the plugin-ui state:\n%s", paneGot)
	}

	if resp := approvalHerdrCall(t, base, "plugin.approve", map[string]any{"plugin_id": "e2e.ask", "trust": trust, "allow": true}); herdrErrorCode(resp) != "" {
		t.Fatalf("plugin.approve: %v", resp)
	}
	ev, raw = readPluginUI(t, c, 15*time.Second)
	_ = os.WriteFile(filepath.Join(art, "after-allow.json"), []byte(raw), 0o644)
	if ev == nil || ev.PluginUI == nil || len(ev.PluginUI.Asks) != 0 {
		t.Fatalf("ASSERTION: after the allow the plugin-ui event still lists a plugin, or none came:\n%s", raw)
	}
}

func attentionPluginAsk(t *testing.T, c *verbConn, within time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(within)
	pace := newPollPace(pollMax)
	for time.Now().Before(deadline) {
		res, code := c.call("list-attention", map[string]any{})
		if code != "" {
			t.Fatalf("list-attention: %s", code)
		}
		items, _ := res["items"].([]any)
		for _, it := range items {
			m, _ := it.(map[string]any)
			if m["plugin"] != nil {
				id, _ := m["request_id"].(string)
				return id
			}
		}
		pace.waitUntil(deadline)
	}
	return ""
}

// TestPanePluginConfirmShownByAPresence: with no TUI attached, a presence
// without dialogs does not count, and a pane's install is refused at once.
// A presence that says it shows dialogs counts: the install waits, the ask
// is in the Inbox with the plugin, and the presence answers Yes with its
// nonce and upgrade_dialog. The install goes through.
func TestPanePluginConfirmShownByAPresence(t *testing.T) {
	r := newConfirmRig(t, "e2e-trust-presence")
	plain := dialVerbs(t, hubSocket(r.base))
	if res, code := plain.call("attach-presence", map[string]any{}); code != "" || res["human_nonce"] == "" {
		t.Fatalf("attach-presence: %s %v", code, res)
	}
	code, took := r.paneInstall(t, trustPlugin(t))()
	said, lines := paneSaid(t, r)
	t.Logf("without dialogs: exit %s after %s", code, took)
	if code == "0" || !strings.Contains(said, "Noclientisattachedtoshowthedialog") || took > 30*time.Second {
		t.Fatalf("ASSERTION: a presence without dialogs counted as a client (exit %s, %s):\n%s", code, took, strings.Join(lines, "\n"))
	}
	plain.close()

	c := dialVerbs(t, hubSocket(r.base))
	res, verr := c.call("attach-presence", map[string]any{"dialogs": true})
	nonce, _ := res["human_nonce"].(string)
	if verr != "" || nonce == "" {
		t.Fatalf("attach-presence dialogs: %s %v", verr, res)
	}
	done := r.paneInstall(t, trustPlugin(t))
	req := attentionPluginAsk(t, c, 60*time.Second)
	if req == "" {
		code, _ := done()
		said, lines := paneSaid(t, r)
		t.Fatalf("ASSERTION: the install did not wait for the presence's dialog (exit %s, %s):\n%s", code, said, strings.Join(lines, "\n"))
	}
	if _, verr := c.call("answer-ask", map[string]any{"request_id": req, "answer": "Yes", "human_nonce": nonce}); verr == "" {
		t.Errorf("ASSERTION: an answer without upgrade_dialog was taken")
	}
	if _, verr := c.call("answer-ask", map[string]any{"request_id": req, "answer": "Yes", "human_nonce": nonce, "upgrade_dialog": true}); verr != "" {
		t.Fatalf("answer-ask: %s", verr)
	}
	code, _ = done()
	said, lines = paneSaid(t, r)
	_ = os.WriteFile(filepath.Join(r.art, "pane.txt"), []byte(strings.Join(lines, "\n")), 0o644)
	if code != "0" || !strings.Contains(said, "Thepersonsaidyes.") {
		t.Errorf("ASSERTION: the install the presence confirmed exited %s:\n%s", code, strings.Join(lines, "\n"))
	}
	if listed, on := trustInstalled(t, r.base); !listed || !on {
		t.Errorf("ASSERTION: after the Yes the plugin is listed=%v on=%v", listed, on)
	}
}
