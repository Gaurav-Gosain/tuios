package tuie2e

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"regexp"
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
	cut    atomic.Bool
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
		if l.cut.Load() {
			continue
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
//   - The flood is 2.8 MB at 2 Mbit/s: about 11 s of bytes. One seq writes
//     it at once, so the pane always outruns the link, even on a slow
//     runner where a shell loop could not. The bytes that
//     cross the link are counted at the link, so a client that got every
//     byte fails the byte check however fast it drew.
//   - The server logs that it sent the pane as screen state and caught up,
//     so the check cannot pass on a flood that the server sent as bytes.
//   - The screen is the far pane's: every line the far daemon captures is on
//     the client screen in order. A stale screen, or one drawn from a lost
//     diff, misses the last lines.
//   - Output after the flood flows as bytes again: typed input reaches the
//     far shell and its output shows.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP screen state"):
//   - with linkConn.stateSync forced off in internal/trpserver/server.go, so
//     the server never sends screen state, the test fails at "the server
//     never logged that the pane went to screen state and caught up".
//   - with the keyframe in internal/trpserver/state.go cut to a bare RIS,
//     the test fails at "the client screen is not the far screen".
//   - with applyState in internal/trpclient/state.go returning at once, the
//     client never acks a state, and the test fails at "the server never
//     logged that the pane went to screen state and caught up".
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
	if err := term.SendKeys("clear; seq 100000 499999; echo FLOOD-$((40+2))\r"); err != nil {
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
	waitUntil(t, "the server never logged that the pane went to screen state and caught up", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "sending screen state") && strings.Contains(log, "caught up, sending output"), log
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

// TestTRPFloodKeepsTheHistory floods a pane over TRP on localhost, a link
// that keeps up with the flood. The server must send the flood as screen
// state, and copy mode on the client must then show the lines just above the
// screen in order, as on a local attach.
//
// What it must do, and how each check could pass wrongly:
//   - The flood is about 2.2 MB. The server must log that the pane floods,
//     so the check cannot pass on a flood that went as bytes, which keeps
//     every line in the history of the client.
//   - Screen state skips the lines that scroll past between two states.
//     Forty rows up from the bottom must show five lines in order from the
//     last 200 of the flood. A client that kept the history of the states
//     shows lines from thousands of lines before the end there.
//   - Output after the flood flows as bytes: the echo of a command shows.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md, "TRP screen state"):
//   - with the call of askForFrame in internal/trpclient/attach.go taken
//     out, the test fails at "forty rows up does not show the lines just
//     above the screen".
func TestTRPFloodKeepsTheHistory(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	writeConfig(t, base, copyCursorConfig+"[appearance]\nscrollback_lines = 300000\n")
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	clientLog := filepath.Join(t.TempDir(), "client.log")
	opts := startOpts{cols: 100, rows: 30, args: []string{"connect", "--pin", srv.pin, srv.uri("/work"), "--log", clientLog}}
	opts.env = append(append([]string{}, copyColorOpts.env...), "SSH_AUTH_SOCK=")
	term := startIn(t, base, opts)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	if err := term.SendKeys("seq -f 'HIST%g' 1 200000; echo FLOOD''END\r"); err != nil {
		t.Fatalf("type the flood: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return hasHistRun(text, 199998, 200000) && strings.Contains(text, "FLOODEND")
	}, 60*time.Second); err != nil {
		t.Fatalf("ASSERTION: the pane does not end with the last lines and the end marker\n%s\n%s", term.Snapshot(), trpReadLog(srv.log))
	}
	waitUntil(t, "the server never logged that the pane floods and caught up", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "floods, sending screen state") && strings.Contains(log, "caught up, sending output"), log
	})
	if err := term.SendKeys("echo AFTER-$((1+1))\r"); err != nil {
		t.Fatalf("type after the flood: %v", err)
	}
	if err := term.WaitForText("AFTER-2", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: output after screen state never showed: %v\n%s", err, term.Snapshot())
	}
	enterCopyModeHere(t, term, "copy mode on the flooded pane")
	ups := make([]any, 40)
	for i := range ups {
		ups[i] = "k"
	}
	sendKeys(t, term, ups...)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		for from := 199800; from <= 199980; from++ {
			if hasHistRun(text, from, from+4) {
				return true
			}
		}
		return false
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: forty rows up does not show the lines just above the screen\n%s", term.Snapshot())
	}
	trpStateArtifact(t, "trp-flood-history", map[string]any{"link": "localhost"}, term.Snapshot())
}

func cellOnCursorRow(s tuitest.Screen, ch string) (found, underline bool) {
	_, row, _ := s.Cursor()
	cols, _ := s.Size()
	for x := cols - 1; x >= 0; x-- {
		c := s.Cell(x, row)
		if c.Content == ch {
			return true, c.Underline
		}
	}
	return false, false
}

// TestTRPPredictiveEchoDrawsKeysBeforeTheEcho types over a link with a
// 300 ms round trip and predictive echo on. Each key must show long before
// its echo can come back, underlined until it does. A password must never
// show, and a key the far side does not echo must come off the screen.
//
// What it must do, and how each check could pass wrongly:
//   - A key shows in under 250 ms. The echo cannot come back in under 300 ms,
//     so only a prediction passes. On a loaded machine a predicted key took
//     156 ms to show, so the limit is not half the round trip.
//   - The predicted cell is underlined, and the underline goes once the echo
//     comes, so a client that drew the key as plain text fails.
//   - After Enter, predictions wait for one key that came true. The password
//     is read with the echo off, so a password that shows at all fails. The
//     far shell is /bin/sh, which is dash on Debian and Ubuntu: read -s is a
//     bash option, so the test turns the echo off with stty.
//   - A key the far program reads without an echo shows, then comes off.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP predictive echo"):
//   - with --predict off, the test fails at "a typed key did not show before
//     its echo could".
//   - with the check of pr.confirmed taken out of draw, the test fails at "a
//     typed password showed".
//   - with the wrong-prediction check taken out of settle, the test fails at
//     "a key the far side did not echo stayed on the screen".
const predictedKeyLimit = 250 * time.Millisecond

func TestTRPPredictiveEchoDrawsKeysBeforeTheEcho(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	link := startUDPLink(t, srv.port, 150*time.Millisecond, 0)
	clientLog := filepath.Join(t.TempDir(), "client.log")
	term := connectThroughLink(t, base, srv, link, clientLog, "--predict", "always")

	if err := term.SendKeys("clear\r"); err != nil {
		t.Fatal(err)
	}
	pause(t, "the far shell clears the screen over a 300 ms round trip", time.Second)
	if err := term.SendKeys("e"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the far shell never echoed the first key", uiTimeout, func() (bool, string) {
		found, _ := cellOnCursorRow(term.Screen(), "e")
		return found, term.Snapshot()
	})
	pause(t, "the predictor counts the first key as come true once its echo is drawn", 500*time.Millisecond)
	col, row, _ := term.Screen().Cursor()

	var lat []time.Duration
	underlined := 0
	for i, r := range "cho PREDICTED" {
		ch := string(r)
		if ch == " " {
			if err := term.SendKeys(ch); err != nil {
				t.Fatal(err)
			}
			pause(t, "a space draws a blank cell, so there is nothing to wait on", 200*time.Millisecond)
			continue
		}
		sent := time.Now()
		if err := term.SendKeys(ch); err != nil {
			t.Fatal(err)
		}
		under := false
		err := term.WaitFor(func(s tuitest.Screen) bool {
			c := s.Cell(col+i, row)
			under = c.Underline
			return c.Content == ch
		}, 2*time.Second)
		if err != nil {
			t.Fatalf("ASSERTION: the key %q never showed: %v\n%s", ch, err, term.Snapshot())
		}
		lat = append(lat, time.Since(sent))
		if under {
			underlined++
		}
		pause(t, "type at the pace of a person", 60*time.Millisecond)
	}
	slices.Sort(lat)
	p50 := lat[len(lat)/2]
	if p50 > predictedKeyLimit {
		t.Fatalf("ASSERTION: a typed key did not show before its echo could: p50 %v over a 300 ms round trip\n%s", p50, term.Snapshot())
	}
	if underlined < len(lat)/2 {
		t.Fatalf("ASSERTION: predicted keys were not underlined: %d of %d\n%s", underlined, len(lat), term.SnapshotStyled())
	}
	waitUntil(t, "the underline stayed after the echo came", uiTimeout, func() (bool, string) {
		s := term.Screen()
		_, row, _ := s.Cursor()
		cols, _ := s.Size()
		for x := range cols {
			if c := s.Cell(x, row); c.Underline && strings.TrimSpace(c.Content) != "" {
				return false, term.SnapshotStyled()
			}
		}
		return true, ""
	})
	if err := term.SendKeys("\r"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the predicted command did not run", uiTimeout, func() (bool, string) {
		txt := term.Screen().Text()
		return strings.Count(txt, "PREDICTED") >= 2, txt
	})

	if err := term.SendKeys("printf PW:; stty -echo; read pw; stty echo; echo; echo GOT-${#pw}\r"); err != nil {
		t.Fatal(err)
	}
	prompt := regexp.MustCompile(`(?m)^[^A-Za-z0-9]*PW:`)
	waitUntil(t, "the password prompt never showed", uiTimeout, func() (bool, string) {
		txt := term.Screen().Text()
		return prompt.MatchString(txt), txt
	})
	for _, r := range "hunter2" {
		if err := term.SendKeys(string(r)); err != nil {
			t.Fatal(err)
		}
		stayTrue(t, "a typed password showed on the screen", 120*time.Millisecond, func() (bool, string) {
			txt := term.Screen().Text()
			return !strings.Contains(txt, "PW:h") && !strings.Contains(txt, "hunt"), txt
		})
	}
	if err := term.SendKeys("\r"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("GOT-7", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the password never reached the far shell: %v\n%s", err, term.Snapshot())
	}

	if err := term.SendKeys("clear; stty raw -echo; dd bs=1 count=1 2>/dev/null; dd bs=1 count=1 of=/dev/null 2>/dev/null; stty sane; echo; echo ROLLBACK-DONE\r"); err != nil {
		t.Fatal(err)
	}
	pause(t, "dd must read the tty in raw mode before Q is typed", 1500*time.Millisecond)
	if err := term.SendKeys("Q"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the far program never echoed Q", uiTimeout, func() (bool, string) {
		found, _ := cellOnCursorRow(term.Screen(), "Q")
		return found, term.Snapshot()
	})
	pause(t, "Z must go to the second dd, which reads with no echo", 200*time.Millisecond)
	if err := term.SendKeys("Z"); err != nil {
		t.Fatal(err)
	}
	shown := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "QZ") }, 2*time.Second) == nil
	if err := term.WaitForText("ROLLBACK-DONE", uiTimeout); err != nil {
		t.Fatalf("the far program never ended: %v\n%s", err, term.Snapshot())
	}
	waitUntil(t, "a key the far side did not echo stayed on the screen", uiTimeout, func() (bool, string) {
		return !strings.Contains(term.Screen().Text(), "QZ"), term.SnapshotStyled()
	})
	alive(t, term, "after predictive echo over TRP")
	ms := make([]float64, len(lat))
	for i, d := range lat {
		ms[i] = float64(d.Microseconds()) / 1000
	}
	trpStateArtifact(t, "trp-predict", map[string]any{
		"link":                   "150 ms each way",
		"key_to_screen_ms":       ms,
		"p50_ms":                 float64(p50.Microseconds()) / 1000,
		"underlined":             underlined,
		"unechoed_key_was_shown": shown,
	}, term.SnapshotStyled())
}
