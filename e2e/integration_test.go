//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSessionIntegrationEndToEnd installs a session-only integration into a
// home of the test's own, runs the hook it wrote the way the harness would,
// and checks the pane carries the conversation id while its state stays what
// it was. It is the whole path: the installer, the agent-hook binary, the
// list-verbs check and set-agent-session on a real daemon.
func TestSessionIntegrationEndToEnd(t *testing.T) {
	e := newEnv(t)
	home := t.TempDir()
	droidDir := filepath.Join(home, ".factory")
	if err := os.MkdirAll(droidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	user := `{"general": {"vimMode": true}}`
	if err := os.WriteFile(filepath.Join(droidDir, "settings.json"), []byte(user), 0o600); err != nil {
		t.Fatal(err)
	}
	withHome := func(extra ...string) []string {
		return append(e.environ(), append([]string{"HOME=" + home}, extra...)...)
	}
	run := func(stdin string, env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command(e.bin, args...)
		cmd.Env = env
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}

	run("", withHome(), "integration", "install", "droid")
	settings, err := os.ReadFile(filepath.Join(droidDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(settings), "agent-hook-event") || !strings.Contains(string(settings), `"vimMode": true`) {
		t.Fatalf("settings.json after install:\n%s", settings)
	}
	var statuses []map[string]any
	if err := json.Unmarshal([]byte(run("", withHome(), "integration", "status", "droid", "--json")), &statuses); err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 1 || statuses[0]["installed"] != true || statuses[0]["current"] != true || statuses[0]["reports"] != "session" {
		t.Fatalf("status: %v", statuses)
	}

	e.mustRun("new", "--detach", "work")
	e.waitForSocket(10 * time.Second)
	c := e.dial()
	windows := c.result(1, "list-windows", map[string]any{"session": "work"}, 5*time.Second)
	wins, _ := windows["windows"].([]any)
	if len(wins) == 0 {
		t.Fatalf("no windows: %v", windows)
	}
	win, _ := wins[0].(map[string]any)["window_id"].(string)
	if win == "" {
		t.Fatalf("list-windows gave no window_id: %v", wins[0])
	}

	payload := `{"hook_event_name":"SessionStart","session_id":"droid-e2e","source":"startup"}`
	in, out := filepath.Join(home, "payload"), filepath.Join(home, "explain")
	if err := os.WriteFile(in, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	e.mustRun("send-text", "-s", "work", "-w", win, "'"+e.bin+"' agent-hook droid --integration 1 --explain <'"+in+"' >'"+out+".tmp' 2>&1; mv '"+out+".tmp' '"+out+"'\n")
	explain := ""
	for deadline := time.Now().Add(20 * time.Second); explain == ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the hook in the pane never ended")
		}
		b, _ := os.ReadFile(out)
		explain = string(b)
	}
	if !strings.Contains(explain, `"applied":true`) {
		t.Fatalf("agent-hook --explain: %s", explain)
	}
	got := c.result(2, "get-agent-state", map[string]any{"session": "work", "window": win}, 5*time.Second)
	if got["agent_session_id"] != "droid-e2e" || got["state"] != "none" {
		t.Fatalf("get-agent-state after the hook: %v", got)
	}

	run("", withHome(), "integration", "uninstall", "droid")
	settings, _ = os.ReadFile(filepath.Join(droidDir, "settings.json"))
	if strings.Contains(string(settings), "agent-hook") || !strings.Contains(string(settings), `"vimMode": true`) {
		t.Fatalf("settings.json after uninstall:\n%s", settings)
	}

	var doctor map[string]any
	if err := json.Unmarshal([]byte(run("", withHome(), "doctor", "agents", "--json")), &doctor); err != nil {
		t.Fatal(err)
	}
	if without, _ := doctor["without_integration"].([]any); len(without) == 0 {
		t.Fatalf("doctor names no harness without an integration: %v", doctor)
	}
}
