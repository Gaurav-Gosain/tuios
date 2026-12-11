//go:build linux || darwin

package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeForeground(t *testing.T) (flag string) {
	t.Helper()
	flag = filepath.Join(t.TempDir(), "fg")
	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := foregroundPGID
	foregroundPGID = func(pid int) (int, bool) {
		if _, err := os.Stat(flag); err == nil {
			return pid, true
		}
		return pid + 1, true
	}
	t.Cleanup(func() { foregroundPGID = old })
	return flag
}

func TestRunTypesNothingWhileAProgramHoldsTheTerminal(t *testing.T) {
	flag := fakeForeground(t)
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	openFakeShell(t, c, "build")
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}

	resp := c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"build","command":"echo typed-probe","timeout":2000}}`)
	if code := errCode(t, resp); code != ErrVerbNotAtPrompt {
		t.Fatalf("run while a program holds the terminal: code %q, want %q (%v)", code, ErrVerbNotAtPrompt, resp)
	}
	time.Sleep(200 * time.Millisecond)
	res := result(t, c.call(t, `{"id":1,"verb":"capture-pane","params":{"session":"work","window":"build"}}`))
	if content, _ := res["content"].(string); strings.Contains(content, "typed-probe") {
		t.Fatalf("run typed into the program:\n%s", content)
	}
}

func TestRunIgnoresAFinishMarkThatTheCommandPrints(t *testing.T) {
	flag := fakeForeground(t)
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	openFakeShell(t, c, "build")

	cmd := "rm " + flag + "; printf '\\033]133;D;0\\007'; sleep 0.5; touch " + flag + "; exit 3"
	params, _ := json.Marshal(map[string]any{"session": "work", "window": "build", "command": cmd, "timeout": 8000})
	res := result(t, c.call(t, `{"id":1,"verb":"run","params":`+string(params)+`}`))
	if res["exit_code"] != float64(3) {
		t.Fatalf("run = %v, want exit_code 3 from the shell", res)
	}
}
