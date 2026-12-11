//go:build linux || darwin

package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func holdConnections(sock, out, args string) {
	parts := strings.SplitN(args, "|", 3)
	n, _ := strconv.Atoi(parts[0])
	first, want := parts[1], parts[2]
	var conns []net.Conn
	for range n {
		c, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			continue
		}
		if _, err := c.Write([]byte(first)); err != nil {
			_ = c.Close()
			continue
		}
		conns = append(conns, c)
	}
	kept := 0
	deadline := time.Now().Add(1500 * time.Millisecond)
	for _, c := range conns {
		_ = c.SetReadDeadline(deadline)
		if want != "" {
			line, _ := bufio.NewReader(c).ReadString('\n')
			if strings.Contains(line, want) {
				kept++
			}
			continue
		}
		var b [1]byte
		if _, err := c.Read(b[:]); err != nil && os.IsTimeout(err) {
			kept++
		}
	}
	if err := os.WriteFile(out+".tmp", []byte(strconv.Itoa(kept)), 0o600); err == nil {
		_ = os.Rename(out+".tmp", out)
	}
	time.Sleep(30 * time.Second)
	for _, c := range conns {
		_ = c.Close()
	}
}

func deadPIDs(t *testing.T, n int) []int {
	t.Helper()
	var out []int
	for pid := 4_000_000; pid > 1000 && len(out) < n; pid-- {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			out = append(out, pid)
		}
	}
	if len(out) < n {
		t.Skip("found no free process ids")
	}
	return out
}

// TestCallersThatAreGoneShareOnePaneShare: the daemon caps one pane at
// maxConnsPerPane connections. A program in a pane can fork children that
// connect and exit while it keeps the sockets. The daemon then reads a peer
// that is gone: no pane places it and its terminal cannot be read. Keyed by
// the dead pid, each child brought a fresh share, and one pane took every
// connection kept for panes. Callers that are gone must share one share.
func TestCallersThatAreGoneShareOnePaneShare(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _ := startTestDaemon(t)
	makeSessionWithWindow(t, d, "gone")
	admitted := 0
	for _, pid := range deadPIDs(t, maxConnsPerPane+8) {
		a, b := net.Pipe()
		t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
		cs := &connState{conn: a, peerPID: pid, done: make(chan struct{})}
		d.pinPeer(cs)
		if release, ok := d.admitPeer(cs); ok {
			admitted++
			t.Cleanup(release)
		}
	}
	if admitted > maxConnsPerPane {
		t.Fatalf("ASSERTION: callers whose processes are gone hold %d connections, want at most %d", admitted, maxConnsPerPane)
	}
}

func runHolders(t *testing.T, d *Daemon, sess *Session, window, sock string, holders, each int, first, want string) int {
	t.Helper()
	dir := t.TempDir()
	var cmds []string
	for i := range holders {
		cmds = append(cmds, helperCommand(t, sock, filepath.Join(dir, fmt.Sprintf("h%d", i)), "hold", fmt.Sprintf("%d|%s|%s", each, first, want))+" &")
	}
	script := filepath.Join(dir, "holders.sh")
	if err := os.WriteFile(script, []byte(strings.Join(cmds, "\n")+"\nwait\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runInPane(t, d, sess, window, "sh "+script)
	total := 0
	for i := range holders {
		n, err := strconv.Atoi(strings.TrimSpace(waitHelper(t, filepath.Join(dir, fmt.Sprintf("h%d", i)))))
		if err != nil {
			t.Fatalf("holder %d: %v", i, err)
		}
		total += n
	}
	return total
}

// TestAnExecLineHoldsAtMostOneShareOfHerdrStreams: the children of an exec
// line are live, in no pane and on no terminal, so each pid was its own
// share, and one line that starts many helpers took the connections kept
// for every pane. Keyed by process group, a line that ran set -m still gave
// each job a share of its own. Every child of one exec line must draw on one
// share.
func TestAnExecLineHoldsAtMostOneShareOfHerdrStreams(t *testing.T) {
	skipWithoutPeerPID(t)
	for _, jobs := range []string{"", "set -m"} {
		name := "jobs in the line's group"
		if jobs != "" {
			name = "jobs under set -m"
		}
		t.Run(name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			makeSessionWithWindow(t, d, "exec-herdr")
			dir := t.TempDir()
			sub := `{"id":"1","method":"events.subscribe","params":{"subscriptions":[{"type":"workspace.created"}]}}` + "\n"
			const holders = 10
			lines := []string{
				"echo $$ > " + filepath.Join(dir, "pid"),
				"while [ ! -e " + filepath.Join(dir, "go") + " ]; do sleep 0.05; done",
				jobs,
			}
			for i := range holders {
				lines = append(lines, helperCommand(t, HerdrSocketPath(sp), filepath.Join(dir, fmt.Sprintf("h%d", i)), "hold", fmt.Sprintf("%d|%s|%s", herdrStreamsPerCaller, sub, "subscription_started"))+" &")
			}
			script := filepath.Join(dir, "holders.sh")
			if err := os.WriteFile(script, []byte(strings.Join(append(lines, "wait"), "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			req, err := json.Marshal(map[string]any{"id": 1, "verb": "exec", "params": map[string]any{"line": "sh " + script, "cwd": dir, "timeout_ms": 60_000}})
			if err != nil {
				t.Fatal(err)
			}
			vc := dialVerb(t, sp)
			vc.send(t, string(req))
			shell, err := strconv.Atoi(strings.TrimSpace(waitHelper(t, filepath.Join(dir, "pid"))))
			if err != nil {
				t.Fatalf("exec shell pid: %v", err)
			}
			own, _ := unix.Getsid(0)
			if sid, err := unix.Getsid(shell); err != nil {
				t.Fatalf("exec shell session: %v", err)
			} else if jobs != "" && sid == own {
				t.Skip("exec lines run in the daemon's session on this tree, so set -m jobs are not one share here")
			}
			if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			total := 0
			for i := range holders {
				n, err := strconv.Atoi(strings.TrimSpace(waitHelper(t, filepath.Join(dir, fmt.Sprintf("h%d", i)))))
				if err != nil {
					t.Fatalf("holder %d: %v", i, err)
				}
				total += n
			}
			if total == 0 {
				t.Fatal("setup: the exec line was served no event stream")
			}
			if total > maxConnsPerPane {
				t.Fatalf("ASSERTION: one exec line holds %d herdr event streams, want at most %d", total, maxConnsPerPane)
			}
		})
	}
}

// TestAPaneHoldsAtMostItsShareOfHerdrStreams: every herdr event stream
// allocates its whole queue when it starts. The herdr socket counted
// connections per pid only, so ten processes in one pane held ten times the
// cap, and a pane that forks could take the daemon's memory. A pane's herdr
// connections must draw on the pane's one share.
func TestAPaneHoldsAtMostItsShareOfHerdrStreams(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "herdr")
	window := sess.GetState().Windows[0].ID
	sub := `{"id":"1","method":"events.subscribe","params":{"subscriptions":[{"type":"workspace.created"}]}}` + "\n"
	got := runHolders(t, d, sess, window, HerdrSocketPath(sp), 10, herdrStreamsPerCaller, sub, "subscription_started")
	if got == 0 {
		t.Fatal("setup: the pane was served no event stream")
	}
	if got > maxConnsPerPane {
		t.Fatalf("ASSERTION: one pane holds %d herdr event streams, want at most %d", got, maxConnsPerPane)
	}
}

// TestAPaneTakesNoLinkSocketSlot: the link sockets are for the link proxy,
// and a pane caller is refused every verb there. The daemon still accepted
// and counted its connection, so a pane that opened every slot and sent one
// byte cut this machine off from its links and paired devices.
func TestAPaneTakesNoLinkSocketSlot(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "linkslots")
	window := sess.GetState().Windows[0].ID
	held := runHolders(t, d, sess, window, LinkSocketPath(sp), 1, maxLinkConnections+16, "{", "")
	if held > 0 {
		t.Errorf("ASSERTION: a pane holds %d connections on the link socket, want 0", held)
	}
	for _, sock := range []string{LinkSocketPath(sp), LinkHumanSocketPath(sp)} {
		c, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			t.Fatalf("dial %s: %v", filepath.Base(sock), err)
		}
		vc := &verbConn{conn: c, r: bufio.NewReader(c)}
		resp := vc.call(t, `{"id":1,"verb":"hello","params":{"protocol":1}}`)
		_ = c.Close()
		if resp["error"] != nil {
			t.Errorf("ASSERTION: a hello from outside every pane on %s while a pane held the link socket: %v", filepath.Base(sock), resp)
		}
	}
}
