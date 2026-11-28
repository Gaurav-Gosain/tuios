//go:build linux || darwin

package session

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestBoxRuleKeepsAManifestHarnessAtThePaneRoot checks a pane started on a
// harness only a manifest names keeps that harness's box rule while it runs,
// and that a pane whose shell holds the terminal is read by the shell rule.
// The first pane runs the e2e fakeclaude program built as bin/agy, which the
// Antigravity manifest names and the name list does not. Its script waits for
// a line nobody types, so agy holds the terminal until the test ends. Check
// the root by the name list alone (isAgent) and the agy pane is read by the
// shell rule.
func TestBoxRuleKeepsAManifestHarnessAtThePaneRoot(t *testing.T) {
	agy := filepath.Join(t.TempDir(), "bin", "agy")
	if out, err := exec.Command("go", "build", "-o", agy, "../../e2e/tui/testdata/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("build the stand-in agy: %v\n%s", err, out)
	}
	off := false
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentAutoDetect: &off})
	sess := makeSessionWithWindow(t, d, "boxrule")
	agyWin, err := sess.AddDaemonWindowWith(NewWindowOptions{Command: []string{agy, "-c", "read -r _"}}, nil)
	if err != nil {
		t.Fatalf("AddDaemonWindowWith: %v", err)
	}

	for _, c := range []struct {
		name, id, comm, want string
	}{
		{"the pane at its shell", sess.GetState().Windows[0].ID, "", ""},
		{"the pane started on agy", agyWin.ID, "agy", "antigravity"},
	} {
		if _, _, err := sess.ApplyAgentReport(c.id, AgentReport{State: AgentStateIdle, Harness: "antigravity"}); err != nil {
			t.Fatalf("ApplyAgentReport: %v", err)
		}
		pty, err := d.resolvePTYForTarget(sess, c.id)
		if err != nil {
			t.Fatalf("resolvePTYForTarget: %v", err)
		}
		// The root holds its terminal, and runs agy once it has exec'd it.
		root := pty.ShellPID()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			pgid, ok := readForegroundPGID(root)
			if ok && pgid == root && (c.comm == "" || agentBaseName(readProcessInfo(root).comm) == c.comm) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the root %d never held its terminal as %q: %d, %v", c.name, root, c.comm, pgid, ok)
			}
		}
		for _, w := range sess.GetState().Windows {
			if w.ID == c.id {
				if got := d.boxRuleHarness(sess, w, pty); got != c.want {
					t.Errorf("%s: boxRuleHarness = %q, want %q", c.name, got, c.want)
				}
			}
		}
	}
}
