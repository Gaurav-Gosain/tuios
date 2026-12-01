package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// TestASlowDaemonStartIsWaitedFor: the daemon that tuios new starts takes
// six seconds to listen, as one did on a loaded CI runner. The command gave
// up after five seconds while the daemon was still starting. It must wait
// for a daemon that runs, say that it waits, and create the session.
//
// How this could pass wrongly, written down first:
//   - The delay could not hold the daemon, so it starts at once. The test
//     asks that the command took at least the delay.
//   - The command could succeed without a daemon behind it. The test lists
//     the session after.
//
// Negative controls: NEGATIVE_CONTROLS.md, "A slow daemon start is waited for".
func TestASlowDaemonStartIsWaitedFor(t *testing.T) {
	requireReal(t, "starts a daemon process that is slow to listen")
	const delay = 6 * time.Second
	base := t.TempDir()
	killDaemon(t, base)
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "daemon_start_delay="+delay.String()))

	start := time.Now()
	out, err := tuiosCLI(t, base, "new", "slow", "--detach")
	took := time.Since(start)
	if err != nil {
		t.Fatalf("tuios new with a daemon that listens after %s: %v\n%s", delay, err, out)
	}
	if took < delay {
		t.Fatalf("tuios new returned after %s, before the daemon's delay of %s: the delay did not hold the daemon", took, delay)
	}
	if !strings.Contains(out, "slow to start") {
		t.Errorf("tuios new did not say that it waits for the daemon:\n%s", out)
	}
	ls, err := tuiosCLI(t, base, "ls")
	if err != nil || !strings.Contains(ls, "slow") {
		t.Fatalf("the session is not listed after the slow start: %v\n%s", err, ls)
	}
	body := fmt.Sprintf("daemon held %s before it listens; tuios new returned after %s\n%s", delay, took.Round(time.Millisecond), out)
	if err := os.WriteFile(filepath.Join(artifactDir(t), "start.txt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log(body)
}
