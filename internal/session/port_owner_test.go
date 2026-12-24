//go:build linux || darwin

package session

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func previewOfAPane(t *testing.T) (d *Daemon, connect func(port int) (*verbConn, map[string]any), run func(script string)) {
	t.Helper()
	if !portsSupported {
		t.Skip("tuios lists no ports on this system")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	d, sp := startTestDaemon(t)
	_, pane, _ := twoWindowSession(t, d, "work")
	d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{config.LinkAllowPreview}}})
	connect = func(port int) (*verbConn, map[string]any) {
		c := dialLink(t, sp)
		result(t, linkPeer(t, c, "phone"))
		return c, callP(c, t, "port-connect", map[string]any{"port": port})
	}
	run = func(script string) {
		path := filepath.Join(t.TempDir(), "server.py")
		if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		result(t, callP(dialVerb(t, sp), t, "send-text", map[string]any{"session": "work", "window": pane, "text": python + " " + path + "\n"}))
	}
	return d, connect, run
}

func waitPanePort(t *testing.T, d *Daemon, port int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !slices.ContainsFunc(d.readPortsSince(time.Now()), func(r portRow) bool { return r.Port == port }) {
		if time.Now().After(deadline) {
			t.Fatal("list-ports never showed the server of the pane")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

const paneServer = `import socket, time
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1)
s.bind(('127.0.0.1', %d))
s.listen(64)
time.sleep(%d)
kept = []
while True:
    c, _ = s.accept()
    c.sendall(b'PANE\n')
    kept.append(c)
`

// TestAPortBelongsToTheProgramThatAccepts: a program outside the panes shares
// the port of a pane's server with SO_REUSEPORT, so the kernel gives it some of
// the connections. A machine that may only preview never gets one of them, and
// still reaches the server of the pane.
//
// Negative control: with paneAccepted replaced by peerOfPane in dialPanePort,
// about half of the connections read OUTSIDE.
func TestAPortBelongsToTheProgramThatAccepts(t *testing.T) {
	d, connect, run := previewOfAPane(t)
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) (err error) {
		if cerr := c.Control(func(fd uintptr) { err = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1) }); cerr != nil {
			return cerr
		}
		return err
	}}
	outside, err := lc.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outside.Close() }()
	hits := make(chan struct{}, 64)
	go func() {
		var kept []net.Conn
		for {
			c, err := outside.Accept()
			if err != nil {
				for _, c := range kept {
					_ = c.Close()
				}
				return
			}
			_, _ = c.Write([]byte("OUTSIDE\n"))
			kept = append(kept, c)
			hits <- struct{}{}
		}
	}()
	port := outside.Addr().(*net.TCPAddr).Port
	run(fmt.Sprintf(paneServer, port, 0))
	waitPanePort(t, d, port)
	ofPane := 0
	for range 24 {
		c, resp := connect(port)
		if resp["error"] != nil {
			mustRefuse(t, resp, ErrVerbPortClosed, "a connection that a program outside the panes accepted")
			continue
		}
		line, _ := c.r.ReadString('\n')
		if line != "PANE\n" {
			t.Errorf("the machine reads %q", line)
		}
		ofPane++
		_ = c.conn.Close()
	}
	t.Logf("%d of 24 connections went to the pane, %d outside", ofPane, len(hits))
	if ofPane == 0 {
		t.Error("the machine never reached the server of the pane")
	}
}

// TestAServerThatAcceptsLateIsReached: a pane's server that is busy when the
// machine connects is waited for.
func TestAServerThatAcceptsLateIsReached(t *testing.T) {
	d, connect, run := previewOfAPane(t)
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	run(fmt.Sprintf(paneServer, port, 2))
	waitPanePort(t, d, port)
	c, resp := connect(port)
	result(t, resp)
	if line, err := c.r.ReadString('\n'); line != "PANE\n" {
		t.Errorf("the server answered %q, %v", line, err)
	}
}

// TestAnExitedPaneHasNoProcess: a pane that stays open after its program ends
// owns no process, also when another program gets the number of the old one.
func TestAnExitedPaneHasNoProcess(t *testing.T) {
	self := &os.Process{Pid: os.Getpid()}
	start := processStart(self)
	for _, c := range []struct {
		name string
		pty  *PTY
		want int
	}{
		{"live", &PTY{proc: self, procStart: start}, self.Pid},
		{"exited", &PTY{proc: self, procStart: start, exited: true}, 0},
		{"the number of another process", &PTY{proc: self, procStart: start - 1}, 0},
		{"no process", &PTY{}, 0},
	} {
		if got := c.pty.livePID(); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// TestReadThePeerOfAConnection reads the accepted side of a connection, a
// connection that waits for accept, and one that the server closed.
func TestReadThePeerOfAConnection(t *testing.T) {
	table := strings.Join([]string{
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode",
		"   0: 0100007F:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 11 1",
		"   1: 0100007F:9C40 0100007F:0BB8 01 00000000:00000000 00:00000000 00000000  1000        0 12 1",
		"   2: 0100007F:0BB8 0100007F:9C40 01 00000000:00000000 00:00000000 00000000  1000        0 13 1",
		"   3: 0100007F:0BB8 0100007F:9C41 01 00000000:00000000 00:00000000 00000000     0        0 0 1",
		"   4: 0100007F:0BB8 0100007F:9C42 05 00000000:00000000 00:00000000 00000000     0        0 0 1",
		"   5: 0000000000000000FFFF00000100007F:0BB9 0000000000000000FFFF00000100007F:9C40 01 00000000:00000000 00:00000000 00000000  1000        0 14 1",
	}, "\n")
	at := netip.MustParseAddrPort
	for _, c := range []struct {
		server, client string
		inode          uint64
		state          peerState
	}{
		{"127.0.0.1:3000", "127.0.0.1:40000", 13, peerOpen},
		{"127.0.0.1:3000", "127.0.0.1:40001", 0, peerWaits},
		{"127.0.0.1:3000", "127.0.0.1:40002", 0, peerGone},
		{"127.0.0.1:3000", "127.0.0.1:40003", 0, peerGone},
		{"127.0.0.1:3001", "127.0.0.1:40000", 14, peerOpen},
	} {
		if inode, state := parseProcNetPeer(table, at(c.server), at(c.client)); inode != c.inode || state != c.state {
			t.Errorf("%s from %s: %d %d, want %d %d", c.server, c.client, inode, state, c.inode, c.state)
		}
	}
}
