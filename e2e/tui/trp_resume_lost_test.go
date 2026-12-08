package tuie2e

import (
	"net"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func freeTRPAddr(t *testing.T) string {
	t.Helper()
	for range 20 {
		udp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatalf("no free UDP port: %v", err)
		}
		addr := udp.LocalAddr().String()
		tcp, err := net.Listen("tcp", addr)
		_ = udp.Close()
		if err != nil {
			continue
		}
		_ = tcp.Close()
		return addr
	}
	t.Fatal("no port is free for both UDP and TCP")
	return ""
}

// TestTRPClientLearnsThatTheServerLostItsSession attaches a full client over
// TRP, then ends the TRP server and starts a new one on the same port. The new
// server has the same key and the same resume token key, so the resume token of
// the client is valid, but it holds no session. It must say so: Welcome is a
// new session. The client then ends its attach and makes a new one, and keys
// reach the far shell again. Before the fix the client never got a connection
// to the new server, because the new server refused its 0-RTT data. With that
// repaired, the server answered "resumed", the client kept an attach that the
// new server did not have, and the screen and the keys were dead for ever.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP resume of a lost session"):
//   - with the Holds check off in accept of trp/session, the test fails at "the
//     new server said it resumed a session that it does not hold".
//   - with Handshake not sending its Hello again after ErrEarlyRejected, the
//     test fails at "the client never connected to the new server".
//   - with Serve of internal/trpserver not closing its connections before it
//     returns, the test fails now and then at "the server stopped and did not
//     tell the client": the process can end before QUIC sends the close.
func TestTRPClientLearnsThatTheServerLostItsSession(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	addr := freeTRPAddr(t)
	srv, stop := startTRPServerOn(t, remote, addr)

	clientLog := t.TempDir() + "/client.log"
	term := startIn(t, base, startOpts{
		args: []string{"connect", "--pin", srv.pin, srv.uri("/work"), "--log", clientLog},
		env:  []string{"SSH_AUTH_SOCK="},
	})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	if err := term.SendKeys("echo ONE-$((6*7))\r"); err != nil {
		t.Fatalf("type into the far shell: %v", err)
	}
	if err := term.WaitForText("ONE-42", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: input over TRP never reached the far shell: %v\n%s", err, term.Snapshot())
	}

	stop()
	waitUntil(t, "ASSERTION: the server stopped and did not tell the client", uiTimeout, func() (bool, string) {
		log := trpReadLog(clientLog)
		return strings.Contains(log, "lost the connection"), log
	})
	srv2, _ := startTRPServerOn(t, remote, addr)
	if srv2.pin != srv.pin || srv2.port != srv.port {
		t.Fatalf("the new server is not the old one: pin %s port %d, want %s %d", srv2.pin, srv2.port, srv.pin, srv.port)
	}
	waitUntil(t, "the client never connected to the new server", bootTimeout, func() (bool, string) {
		log := trpReadLog(clientLog)
		return strings.Count(log, "trp: connected to") >= 2, log
	})
	if log := trpReadLog(srv2.log); strings.Contains(log, "trp: resumed session") {
		t.Fatalf("ASSERTION: the new server said it resumed a session that it does not hold:\n%s", log)
	}
	if log := trpReadLog(clientLog); strings.Contains(log, "resumed the session") {
		t.Fatalf("ASSERTION: the client took the new server for its old session:\n%s", log)
	}
	waitUntil(t, "the client never said that the server lost the session", uiTimeout, func() (bool, string) {
		log := trpReadLog(clientLog)
		return strings.Contains(log, "the server no longer holds the session"), log + "\n" + term.Snapshot()
	})
	waitUntil(t, "ASSERTION: keys never reached the far shell after the server started again", bootTimeout, func() (bool, string) {
		if strings.Contains(term.Screen().Text(), "TWO-25") {
			return true, ""
		}
		_ = term.SendKeys("echo TWO-$((5*5))\r")
		return false, term.Snapshot() + "\n" + trpReadLog(clientLog)
	})
	if !strings.Contains(term.Screen().Text(), "ONE-42") {
		t.Fatalf("ASSERTION: the client is not on its far session again:\n%s", term.Snapshot())
	}
	alive(t, term, "after the TRP server started again")
}
