package tuie2e

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type udpLink struct {
	ln     *net.UDPConn
	up     *net.UDPConn
	delay  time.Duration
	rate   float64
	client atomic.Pointer[net.UDPAddr]
	down   atomic.Int64
	mu     sync.Mutex
	free   [2]time.Time
}

func startUDPLink(t *testing.T, serverPort int, delay time.Duration, rate float64) *udpLink {
	t.Helper()
	ln, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen for the link: %v", err)
	}
	up, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: serverPort})
	if err != nil {
		t.Fatalf("dial the server through the link: %v", err)
	}
	l := &udpLink{ln: ln, up: up, delay: delay, rate: rate}
	t.Cleanup(func() { _ = ln.Close(); _ = up.Close() })
	go l.pump(0, func() (int, []byte, error) {
		b := make([]byte, 2048)
		n, from, err := ln.ReadFromUDP(b)
		if err == nil {
			l.client.Store(from)
		}
		return n, b, err
	}, func(b []byte) { _, _ = up.Write(b) })
	go l.pump(1, func() (int, []byte, error) {
		b := make([]byte, 2048)
		n, err := up.Read(b)
		return n, b, err
	}, func(b []byte) {
		if to := l.client.Load(); to != nil {
			l.down.Add(int64(len(b)))
			_, _ = ln.WriteToUDP(b, to)
		}
	})
	return l
}

func (l *udpLink) port() int { return l.ln.LocalAddr().(*net.UDPAddr).Port }

func (l *udpLink) pump(dir int, read func() (int, []byte, error), send func([]byte)) {
	for {
		n, b, err := read()
		if err != nil {
			return
		}
		pkt := b[:n]
		now := time.Now()
		at := now
		if l.rate > 0 {
			l.mu.Lock()
			start := l.free[dir]
			if start.Before(now) {
				start = now
			}
			if start.Sub(now) > 100*time.Millisecond {
				l.mu.Unlock()
				continue
			}
			at = start.Add(time.Duration(float64(n*8) / l.rate * float64(time.Second)))
			l.free[dir] = at
			l.mu.Unlock()
		}
		time.AfterFunc(at.Add(l.delay).Sub(now), func() { send(pkt) })
	}
}

func connectThroughLink(t *testing.T, base string, srv trpServer, link *udpLink, clientLog string, extra ...string) *tuitest.Terminal {
	t.Helper()
	args := append([]string{"connect", "--pin", srv.pin, "tuios://127.0.0.1:" + strconv.Itoa(link.port()) + "/work", "--log", clientLog}, extra...)
	term := startIn(t, base, startOpts{cols: 100, rows: 30, args: args, env: []string{"SSH_AUTH_SOCK="}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	return term
}

func trpStateArtifact(t *testing.T, name string, v any, screen string) {
	t.Helper()
	dir := os.Getenv("TUIOS_E2E_FRAMES")
	if dir == "" {
		dir = t.TempDir()
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, name+".json"), append(b, '\n'), 0o644)
	_ = os.WriteFile(filepath.Join(dir, name+".txt"), []byte(screen), 0o644)
	t.Logf("artifact: %s.json and %s.txt in %s", name, name, dir)
}

func missingLines(far, near string) []string {
	rows := strings.Split(near, "\n")
	var missing []string
	at := 0
	for line := range strings.SplitSeq(far, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		i := slices.IndexFunc(rows[at:], func(r string) bool { return strings.Contains(r, line) })
		if i < 0 {
			missing = append(missing, line)
			continue
		}
		at += i + 1
	}
	return missing
}

// TestTRPStateSyncShowsTheNewestScreen floods a pane over a slow link with
// screen state on. The client must show the end of the flood with far fewer
// bytes than the flood, show the same screen as the far pane, and go back to
// output afterwards.
//
// What it must do, and how each check could pass wrongly:
//   - The flood is 2.8 MB at 2 Mbit/s: about 11 s of bytes. The bytes that
//     cross the link are counted at the link, so a client that got every
//     byte fails the byte check however fast it drew.
//   - The server logs that the pane fell behind and caught up, so the check
//     cannot pass on a flood that never filled the link.
//   - The screen is the far pane's: every line the far daemon captures is on
//     the client screen in order. A stale screen, or one drawn from a lost
//     diff, misses the last lines.
//   - Output after the flood flows as bytes again: typed input reaches the
//     far shell and its output shows.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP screen state"):
//   - with linkConn.stateSync forced off in internal/trpserver/server.go, so
//     the server never sends screen state, the client falls minutes behind
//     and the test fails at "the client never showed the end of the flood".
//   - with the keyframe in internal/trpserver/state.go cut to a bare RIS,
//     the test fails at "the client screen is not the far screen".
//   - with applyState in internal/trpclient/state.go returning at once, the
//     client never acks a state, and the test fails at "the server never
//     logged that the pane fell behind and caught up".
func TestTRPStateSyncShowsTheNewestScreen(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	link := startUDPLink(t, srv.port, 25*time.Millisecond, 2e6)
	clientLog := filepath.Join(t.TempDir(), "client.log")
	term := connectThroughLink(t, base, srv, link, clientLog, "--state-sync")

	before := link.down.Load()
	start := time.Now()
	if err := term.SendKeys("clear; for i in $(seq 100 499); do seq ${i}000 ${i}999; sleep 0.01; done; echo FLOOD-$((40+2))\r"); err != nil {
		t.Fatalf("type the flood: %v", err)
	}
	if err := term.WaitForText("FLOOD-42", 60*time.Second); err != nil {
		t.Fatalf("ASSERTION: the client never showed the end of the flood: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(srv.log))
	}
	took := time.Since(start)
	got := link.down.Load() - before
	const flood = 400 * 1000 * 7
	if got > flood/2 {
		t.Fatalf("ASSERTION: the client got the whole flood: %d bytes crossed the link for a flood of %d\n%s", got, flood, trpReadLog(srv.log))
	}
	waitUntil(t, "the server never logged that the pane fell behind and caught up", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "fell behind, sending screen state") && strings.Contains(log, "caught up, sending output"), log
	})
	waitUntil(t, "the client screen is not the far screen", uiTimeout, func() (bool, string) {
		far, _ := tuiosCLI(t, remote, "capture-pane", "-s", "work")
		near := term.Screen().Text()
		missing := missingLines(far, near)
		return len(missing) == 0 && strings.Contains(far, "FLOOD-42"), "far:\n" + far + "\nnear:\n" + near + "\nmissing: " + strings.Join(missing, " | ")
	})
	if err := term.SendKeys("echo AFTER-$((1+1))\r"); err != nil {
		t.Fatalf("type after the flood: %v", err)
	}
	if err := term.WaitForText("AFTER-2", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: output after screen state never showed: %v\n%s", err, term.Snapshot())
	}
	alive(t, term, "after screen state over TRP")
	trpStateArtifact(t, "trp-state-sync", map[string]any{
		"flood_bytes":      flood,
		"link_bytes_down":  got,
		"seconds_to_final": took.Seconds(),
		"link":             "25 ms each way, 2 Mbit/s each way, 100 ms queue",
	}, term.Snapshot())
}
