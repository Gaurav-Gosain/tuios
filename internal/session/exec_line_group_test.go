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

// TestAnExecLineLeavesNoCallerThatActsAsThePerson: an exec line runs with no
// terminal and no TUIOS variable. A process it leaves with a parent outside
// the daemon, by a subshell that exits or by a line that returns, found no
// daemon on its parent chain and was served as the person. It must either
// count as a daemon child, which is in a pane for every gate, or be gone.
func TestAnExecLineLeavesNoCallerThatActsAsThePerson(t *testing.T) {
	skipWithoutPeerPID(t)
	_, sp := startTestDaemon(t)
	req := `{"id":1,"verb":"pane-grants"}`

	runLine := func(line string) map[string]any {
		t.Helper()
		params, err := json.Marshal(map[string]any{"line": line, "timeout_ms": 20000})
		if err != nil {
			t.Fatal(err)
		}
		c := dialVerb(t, sp)
		_ = c.conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		c.send(t, `{"id":1,"verb":"exec","params":`+string(params)+`}`)
		line2, err := c.r.ReadBytes('\n')
		if err != nil {
			t.Fatalf("exec: %v", err)
		}
		var resp map[string]any
		if err := json.Unmarshal(line2, &resp); err != nil {
			t.Fatalf("exec answer %q: %v", line2, err)
		}
		return result(t, resp)
	}
	helper := func(out string) string {
		return helperDetachEnv + "=1 " + helperCommand(t, sp, out, "send", req)
	}
	notPerson := func(t *testing.T, raw string) {
		t.Helper()
		if !strings.Contains(raw, `"pane":true`) {
			t.Errorf("the caller was served as the person: %s", raw)
		}
	}

	t.Run("orphaned while the line runs", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out")
		line := "( " + helper(out) + " & ); i=0; while [ ! -e '" + out + "' ] && [ $i -lt 300 ]; do sleep 0.05; i=$((i+1)); done"
		res := runLine(line)
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("the helper wrote nothing: %v (exec: %v)", err, res)
		}
		notPerson(t, string(raw))
	})

	t.Run("left behind when the line returns", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out")
		line := "( sleep 1; " + helperCommand(t, sp, out, "send", req) + " ) >/dev/null 2>&1 &"
		res := runLine(line)
		if d, _ := res["duration_ms"].(float64); d > 900 {
			t.Fatalf("setup: the line took %vms, so the child did not stay behind", d)
		}
		time.Sleep(4 * time.Second)
		raw, err := os.ReadFile(out)
		if err != nil {
			return
		}
		notPerson(t, string(raw))
	})
}
