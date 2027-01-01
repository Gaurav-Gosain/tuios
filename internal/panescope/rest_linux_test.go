package panescope

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestServesFor: a program that serves a client outside the pane may still be
// wanted, and so may one that listens on a TCP port, also with no client. One
// that serves nobody on a Unix socket, or only a program of its own pane, is
// idle. A program that is itself a client of something outside is idle too.
func TestServesFor(t *testing.T) {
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
			check := func(when string, want bool, pids ...int) {
				t.Helper()
				held, err := socketsOf(pids)
				if err != nil {
					t.Fatal(err)
				}
				socks, err := allSockets()
				if err != nil {
					t.Fatal(err)
				}
				if got := servesFor(socks, held); (got != "") != want {
					t.Errorf("%s: %q, want a reason to keep it: %v", when, got, want)
				}
			}
			tcp := c.network == "tcp"
			check("no client", tcp, cmd.Process.Pid)
			conn, err := net.Dial(c.network, line[:len(line)-1])
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
				t.Fatal(err)
			}
			check("a client outside", true, cmd.Process.Pid)
			check("the client is in the pane", tcp, cmd.Process.Pid, os.Getpid())
			check("only the client is in the pane", false, os.Getpid())
		})
	}
}
