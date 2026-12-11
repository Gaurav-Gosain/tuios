//go:build linux || darwin

package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAnExecLineEndsTheJobsItStartedUnderSetM: an exec line ran in a process
// group that the daemon killed when the line returned or ran out of time. A
// line that ran set -m gave each job a process group of its own, so the job
// outlived the line and its timeout. Every job of the line must end with it.
func TestAnExecLineEndsTheJobsItStartedUnderSetM(t *testing.T) {
	skipWithoutPeerPID(t)
	_, sp := startTestDaemon(t)
	for _, tc := range []struct {
		name    string
		tail    string
		timeout int
	}{
		{"when the line returns", "", 20000},
		{"when the line runs out of time", "; sleep 30", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			started, late := filepath.Join(dir, "started"), filepath.Join(dir, "late")
			line := "set -m; ( echo started > '" + started + "'; sleep 2; echo late > '" + late + "' ) >/dev/null 2>&1 &" +
				" i=0; while [ ! -e '" + started + "' ] && [ $i -lt 100 ]; do sleep 0.05; i=$((i+1)); done" + tc.tail
			params, err := json.Marshal(map[string]any{"line": line, "timeout_ms": tc.timeout})
			if err != nil {
				t.Fatal(err)
			}
			c := dialVerb(t, sp)
			_ = c.conn.SetReadDeadline(time.Now().Add(30 * time.Second))
			c.send(t, `{"id":1,"verb":"exec","params":`+string(params)+`}`)
			if _, err := c.r.ReadBytes('\n'); err != nil {
				t.Fatalf("exec: %v", err)
			}
			if _, err := os.Stat(started); err != nil {
				t.Fatalf("setup: the job did not start: %v", err)
			}
			time.Sleep(3 * time.Second)
			if _, err := os.Stat(late); err == nil {
				t.Errorf("ASSERTION: a set -m job of the exec line ran on after the line ended")
			}
		})
	}
}
