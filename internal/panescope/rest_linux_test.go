package panescope

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestWaitsFor: a program that listens may still be wanted, also with no client,
// and so may one that is a client of something outside the pane. What is left
// when both ends close is idle. An empty tuios daemon may listen on its Unix
// socket, and not on a port.
func TestWaitsFor(t *testing.T) {
	for _, c := range []struct{ network, addr string }{
		{"unix", filepath.Join(t.TempDir(), "s")},
		{"tcp", "127.0.0.1:0"},
	} {
		t.Run(c.network, func(t *testing.T) {
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), restHelper+"="+c.network+" "+c.addr)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			line, err := bufio.NewReader(out).ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			check := func(when string, want bool, empty map[int]bool, pids ...int) {
				t.Helper()
				held, err := socketsOf(pids)
				if err != nil {
					t.Fatal(err)
				}
				socks, err := allSockets()
				if err != nil {
					t.Fatal(err)
				}
				if got := waitsFor(socks, held, empty); (got != "") != want {
					t.Errorf("%s: %q, want a reason to keep it: %v", when, got, want)
				}
			}
			tcp := c.network == "tcp"
			server := map[int]bool{cmd.Process.Pid: true}
			check("no client", true, nil, cmd.Process.Pid)
			check("an empty daemon with no client", tcp, server, cmd.Process.Pid)
			check("no socket", false, nil, os.Getpid())
			conn, err := net.Dial(c.network, line[:len(line)-1])
			if err != nil {
				t.Fatal(err)
			}
			if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
				t.Fatal(err)
			}
			check("an empty daemon with a client outside", true, server, cmd.Process.Pid)
			check("an empty daemon with its client", tcp, server, cmd.Process.Pid, os.Getpid())
			check("only the client is in the pane", true, nil, os.Getpid())
			_ = conn.Close()
			check("the client closed", false, nil, os.Getpid())
		})
	}
}
