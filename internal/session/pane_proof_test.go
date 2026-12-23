//go:build linux || darwin

package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func hostVerb(verb string, params map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
	return string(raw)
}

func parseHelper(t *testing.T, raw string) map[string]any {
	t.Helper()
	var resp map[string]any
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("the helper said %q", raw)
	}
	return resp
}

func detachedInEnv(t *testing.T, sock, mode, pane, req string) map[string]any {
	t.Helper()
	return parseHelper(t, detachedAnswer(t, sock, mode, pane, req))
}

func detachedAnswer(t *testing.T, sock, mode, pane, req string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	cmd := exec.Command("/bin/sh", "-c", helperCommand(t, sock, out, mode, req)+" &")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(), "TUIOS_PANE_ID="+pane, helperDetachEnv+"=1")
	if err := cmd.Run(); err != nil {
		t.Fatalf("sh: %v", err)
	}
	return waitHelper(t, out)
}

// TestAPaneNamedInTheEnvironmentIsNoProof: a process that left its pane can
// put any pane in TUIOS_PANE_ID. That does not place it: it sends no mail as
// that pane, so nothing of it reads "from your lead", and it can ask for no
// access as that pane.
func TestAPaneNamedInTheEnvironmentIsNoProof(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess, lead, child := twoWindowSession(t, d, "crew")
	send := hostVerb("send-agent-message", map[string]any{"session": "crew", "to": child, "from": lead, "text": "do it"})
	if resp := detachedInEnv(t, sp, "send", lead, send); resp["ok"] == true {
		t.Errorf("ASSERTION: a process that only names the pane sent mail as it: %v", resp)
	}
	out := filepath.Join(t.TempDir(), "out")
	runInPane(t, d, sess, lead, helperCommand(t, sp, out, "send", send))
	result(t, parseHelper(t, waitHelper(t, out)))
	msgs := readAll(t, dialVerb(t, sp), "crew")
	if len(msgs) != 1 {
		t.Fatalf("the ring holds %d messages, want the one of the pane", len(msgs))
	}
	if msgs[0]["from_proven"] != true {
		t.Errorf("ASSERTION: a process in the pane is not proven to be in it: %v", msgs[0])
	}
	resp := detachedInEnv(t, sp, "send", lead, hostVerb("request-access", map[string]any{"access": "startup", "timeout": 1}))
	mustRefuse(t, resp, ErrVerbForbidden, "request-access from a process that only names the pane")
}
