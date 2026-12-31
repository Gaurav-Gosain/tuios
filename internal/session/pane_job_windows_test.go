//go:build windows

package session

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// TestSocketPeerPIDOnWindows reads the pid of a caller from a real socket.
// Windows 11 build 26300 gives the pid and reports 0 bytes returned, and the
// daemon took that for no pid, so it counted every caller as inside a pane and
// refused each image paste of the person.
//
// Refuse a length of 0 in returnedPeerPID and this fails on such a build.
func TestSocketPeerPIDOnWindows(t *testing.T) {
	dir, err := os.MkdirTemp("", "pp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	client, err := net.Dial("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })

	if got := socketPeerPID(server); got != os.Getpid() {
		t.Errorf("socketPeerPID = %d, want this process, %d", got, os.Getpid())
	}
}

// TestReturnedPeerPID covers the lengths that one Windows build does not all
// give: a pid counts when the call reports its full size or 0 bytes, and any
// other length is refused.
func TestReturnedPeerPID(t *testing.T) {
	for _, c := range []struct {
		pid, n uint32
		want   int
	}{
		{4101, 4, 4101},
		{4101, 0, 4101},
		{0, 0, 0},
		{4101, 2, 0},
		{4101, 8, 0},
	} {
		if got := returnedPeerPID(c.pid, c.n); got != c.want {
			t.Errorf("returnedPeerPID(%d, %d) = %d, want %d", c.pid, c.n, got, c.want)
		}
	}
}
