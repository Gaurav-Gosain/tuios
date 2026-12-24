package tuie2e

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// TestAnUpgradeWhoseCallerLeftFreezesNothing asks for an upgrade and hangs up
// at once. The daemon stopped its requests for the upgrade, so it must drop
// the upgrade when the answer cannot be sent, and answer the next caller. The
// limit is well under the 5 s after which the daemon gives up by itself.
func TestAnUpgradeWhoseCallerLeftFreezesNothing(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	second := copyTuios(t)
	newCommandWindow(t, base, "e2e-left", "anchor", false, "sh", "-c", "exec sleep 600")
	img := helloImage(t, base)

	conn, err := net.DialTimeout("unix", frameSocket(base), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, `{"id":1,"verb":"test-handoff","params":{"binary":%q}}`+"\n", second); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	started := time.Now()
	waitUntil(t, "the daemon to drop the upgrade", 20*time.Second, func() (bool, string) {
		logs := daemonLogTail(base, 200)
		return strings.Contains(logs, "Live upgrade abandoned"), logs
	})
	after := helloImage(t, base)
	took := time.Since(started)
	if after.Instance != img.Instance {
		t.Fatalf("the daemon changed from %s to %s, so the caller did not leave in time", img.Instance, after.Instance)
	}
	if took > 3*time.Second {
		t.Fatalf("ASSERTION: the daemon answered %s after the caller left\n%s", took, daemonLogTail(base, 20))
	}
}
