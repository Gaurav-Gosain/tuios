package tuie2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestABigCopyOverTRPSpreadsOverSeveralConnections copies a 64 MiB file from
// a host linked over TRP, with the path set to want four connections. The
// near daemon must open more QUIC connections for the copy, the file must
// arrive with the bytes of the original, and the extra connections and their
// UDP sockets must close within seconds of being idle.
func TestABigCopyOverTRPSpreadsOverSeveralConnections(t *testing.T) {
	near, env, _, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "trp_lanes=4,lane_idle_ms=1000")
	waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
		h, out := farHost(t, near, env)
		return h.Status == "up", out
	})
	far := srv.base
	writeRemoteConfig(t, far, "[hosts.\"*\"]\nfiles_roots = [\"~\"]\nfiles_min_free = \"0\"\n")
	const size = 64 << 20
	src := filepath.Join(farHome(far), "big.bin")
	want := randomFile(t, src, size)
	dst := filepath.Join(near, "copy.bin")
	pid := daemonPID(t, near)
	before := udpSockets(t, pid)

	var row transferRow
	dialFileVerbs(t, near).must("transfer-start", map[string]any{
		"src": map[string]any{"host": "far", "path": src},
		"dst": map[string]any{"path": dst},
	}, &row)
	most := before
	waitUntil(t, "ASSERTION: the copy did not end", 60*time.Second, func() (bool, string) {
		most = max(most, udpSockets(t, pid))
		row = transferNow(t, near, row.ID)
		return row.State == "done" || row.State == "failed", row.State
	})
	t.Logf("UDP sockets of the near daemon: %d before the copy, %d at most during it", before, most)
	if row.State != "done" {
		t.Fatalf("ASSERTION: the copy ended %s: %s", row.State, row.Error)
	}
	if !row.Verified || row.SHA256 != want || fileSHA(t, dst) != want {
		t.Fatalf("ASSERTION: the copy is not the original: verified %v, sha256 %s, want %s", row.Verified, row.SHA256, want)
	}
	var listed struct {
		Hosts []struct {
			Host string `json:"host"`
			Path struct {
				Carrier string  `json:"carrier"`
				Remote  string  `json:"remote"`
				RTT     float64 `json:"rtt_ms"`
				Sent    uint64  `json:"packets_sent"`
			} `json:"path"`
		} `json:"hosts"`
	}
	dialFileVerbs(t, near).must("list-hosts", nil, &listed)
	if len(listed.Hosts) != 1 || listed.Hosts[0].Path.Carrier != "quic" || listed.Hosts[0].Path.Remote == "" || listed.Hosts[0].Path.RTT <= 0 || listed.Hosts[0].Path.Sent == 0 {
		t.Fatalf("ASSERTION: the host list does not give the path of the TRP link: %+v", listed.Hosts)
	}
	if most < before+2 {
		t.Fatalf("ASSERTION: the copy opened %d more QUIC connections, want at least 2", most-before)
	}
	t.Cleanup(func() {
		if t.Failed() {
			log, _ := os.ReadFile(filepath.Join(xdgDir(near, "XDG_STATE_HOME"), "tuios", "daemon.log"))
			t.Logf("near log:\n%s", log)
		}
	})
	waitUntil(t, "the extra QUIC connections stayed open after the copy", 10*time.Second, func() (bool, string) {
		n := udpSockets(t, pid)
		return n <= before, strconv.Itoa(n) + " UDP sockets, " + strconv.Itoa(before) + " before the copy"
	})
}

func udpSockets(t *testing.T, pid int) int {
	t.Helper()
	inodes := map[string]bool{}
	for _, table := range []string{"udp", "udp6"} {
		data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "net", table))
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if f := strings.Fields(line); i > 0 && len(f) > 9 {
				inodes[f[9]] = true
			}
		}
	}
	fds, err := os.ReadDir(filepath.Join("/proc", strconv.Itoa(pid), "fd"))
	if err != nil {
		t.Fatalf("read the fds of the near daemon: %v", err)
	}
	n := 0
	for _, fd := range fds {
		link, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "fd", fd.Name()))
		if err != nil || !strings.HasPrefix(link, "socket:[") {
			continue
		}
		if inodes[strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")] {
			n++
		}
	}
	return n
}
