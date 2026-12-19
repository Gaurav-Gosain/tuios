package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestABigCopySpreadsOverSeveralConnections copies a 64 MiB file from a
// host and back to it. The host's ssh carries 8 MB/s per connection, so one
// connection needs 8 s for each way. Each copy must finish in under 5.5 s,
// so it ran over more than one connection, and must arrive with the bytes
// of the original. The extra connections close again when they are idle.
func TestABigCopySpreadsOverSeveralConnections(t *testing.T) {
	const (
		size  = 64 << 20
		rate  = 8 << 20
		limit = 5500 * time.Millisecond
	)
	for _, dir := range []string{"from", "to"} {
		t.Run(dir, func(t *testing.T) {
			base := t.TempDir()
			remote := remoteMachine(t)
			ssh := writeThrottledFakeSSH(t, base, remote, rate, 1<<20, 0, dir == "to")
			hubWithFileHost(t, base, remote, ssh, "TUIOS_TEST_KNOBS=lane_idle_ms=1000")
			t.Cleanup(func() {
				if t.Failed() {
					log, _ := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
					t.Logf("hub log:\n%s", log)
				}
			})

			src := map[string]any{"path": filepath.Join(base, "big.bin")}
			dst := map[string]any{"host": "build", "path": filepath.Join(farHome(remote), "copy.bin")}
			want := randomFile(t, src["path"].(string), size)
			land := dst["path"].(string)
			if dir == "from" {
				want = randomFile(t, filepath.Join(remote, "big.bin"), size)
				src = map[string]any{"host": "build", "path": filepath.Join(remote, "big.bin")}
				dst = map[string]any{"path": filepath.Join(base, "copy.bin")}
				land = dst["path"].(string)
			}

			start := time.Now()
			var row transferRow
			dialFileVerbs(t, base).must("transfer-start", map[string]any{"src": src, "dst": dst}, &row)
			links := 0
			waitUntil(t, "ASSERTION: the copy did not end", 60*time.Second, func() (bool, string) {
				links = max(links, countSlowLinks(t, base))
				row = transferNow(t, base, row.ID)
				return row.State == "done" || row.State == "failed", row.State
			})
			took := time.Since(start)
			t.Logf("copy %s build: %s, %d connections at most, %.1f MB/s", dir, took.Round(time.Millisecond), links, float64(size)/took.Seconds()/1e6)

			if row.State != "done" {
				t.Fatalf("ASSERTION: the copy ended %s: %s", row.State, row.Error)
			}
			if !row.Verified || row.SHA256 != want {
				t.Fatalf("ASSERTION: the copy was not checked against the original: verified %v, sha256 %s, want %s", row.Verified, row.SHA256, want)
			}
			if got := fileSHA(t, land); got != want {
				t.Fatalf("ASSERTION: the file in place is not the original: %s, want %s", got, want)
			}
			if links < 2 {
				t.Fatalf("ASSERTION: the copy used %d connection to build, want more than one", links)
			}
			if took > limit {
				t.Fatalf("ASSERTION: the copy took %s, more than %s, which one connection at 8 MB/s cannot beat", took.Round(time.Millisecond), limit)
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(land), ".copy.bin.tuios-part*")); len(left) > 0 {
				t.Fatalf("ASSERTION: a part file was left behind: %v", left)
			}
			waitUntil(t, "ASSERTION: connections to build stayed open after the copy ended, want only the link", 15*time.Second, func() (bool, string) {
				n := countSlowLinks(t, base)
				return n <= 1, strconv.Itoa(n) + " connections"
			})
		})
	}
}

func countSlowLinks(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-ww", "-o", "args=").Output()
	if err != nil {
		t.Fatalf("list processes: %v", err)
	}
	n := 0
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "/") && strings.Contains(line, throttleMarker+" "+dir) && strings.Contains(line, "stdio-proxy") {
			n++
		}
	}
	return n
}
