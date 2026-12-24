package main

import (
	"errors"
	"strings"
	"testing"

	trpsession "tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// TestEachRefusalOfATRPServerHasItsNextStep gives each reason of the server as
// it is on the wire. Each known one shows fixed text and one step, and none
// shows what a server put after it or tells the person to stop a daemon.
func TestEachRefusalOfATRPServerHasItsNextStep(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range []struct{ wire, want, fix string }{
		{trplink.ReasonLinkOnly + ", so the server does not run verbs for it", "opens host links only", "tuios attach --host NAME"},
		{trplink.ReasonSessions + ". Close a tuios connect of this key, then try again", "too many sessions", "close a 'tuios connect'"},
		{trplink.ReasonVerbs + ". Wait", "too many verbs", "wait until"},
		{trplink.ReasonConns + ". Close", "too many connections", "events stream"},
		{trplink.ReasonAttaches + ". Close one, then try again", "too many attaches", "close an attach"},
		{trplink.ReasonMemory + ". Close", "all the memory", "close an attach"},
		{trplink.ReasonSessionGone + ". Connect again", "while the client resumed it", "run this command again"},
		{trplink.ReasonSessionEnd, "ended: the server ended the session.", "run this command again"},
		{trplink.ReasonDaemonEnd, "ended: the daemon on the server ended the attach", "run this command again"},
		{trplink.ReasonAttachEnd, "ended: the server ended the attach", "run this command again"},
		{trplink.ReasonDaemonDown + ": dial unix /RAW: no such file", "cannot reach its tuios daemon", "start tuios on the server"},
		{trplink.ReasonFamily + "RAW from a client", "does not support this type of stream", "update tuios on the server"},
		{trplink.ReasonForwards, "too many forwards", "close a forwarded connection"},
		{trplink.ReasonPort + "8080 of the server", "nothing answers on port 8080 of the server", "uses port 8080"},
		{trplink.ReasonTokenFamily + "RAW", "an agent token cannot open", "SSH key"},
		{trplink.ReasonTokenStream + "transfer", "does not allow the stream transfer", "create --stream transfer'"},
		{trplink.ReasonTokenStream + "attach", "does not allow the stream attach", "create --stream attach'"},
		{trplink.ReasonTokenStream + "forward", "does not allow the stream forward", "--stream forward --port PORT'"},
		{trplink.ReasonTokenPort + "9090", "does not allow a forward to port 9090", "--port 9090'"},
		{trplink.ReasonTokenGrants + ", so the server refused the request", "did not take the grants", "new token"},
	} {
		for _, r := range trpRefusals {
			if strings.HasPrefix(c.wire, r.reason) {
				seen[r.reason] = true
				break
			}
		}
		for _, err := range []error{
			&trplink.PeerError{Message: c.wire},
			&trpsession.ForwardError{Message: c.wire},
			&trplink.TransferError{Msg: c.wire},
			&session.VerbCallError{Message: c.wire},
			&transport.CloseError{Code: trpsession.CodeNotAllowed, Reason: c.wire, Remote: true},
		} {
			got := explainRefusal("box:7878", err).Error()
			_, fix, ok := strings.Cut(got, "\nFix: ")
			if !ok || !strings.Contains(got, c.want) || !strings.Contains(fix, c.fix) || !strings.Contains(got, "box:7878") {
				t.Errorf("%T %q shows:\n%s", err, c.wire, got)
			}
			if strings.Contains(got, "RAW") || strings.Contains(got, "kill-server") || strings.Contains(got, "VALUE") {
				t.Errorf("%T %q shows text it must not:\n%s", err, c.wire, got)
			}
		}
	}
	for _, r := range trpRefusals {
		if !seen[r.reason] {
			t.Errorf("no case for the reason %q", r.reason)
		}
	}
}

// TestAnUnknownRefusalShowsAsPlainText: the text of a server is text of
// another machine, so an unknown reason shows on one line with no escape
// codes, no hidden characters and a limit.
func TestAnUnknownRefusalShowsAsPlainText(t *testing.T) {
	hidden := string([]rune{0x202e, 0x200b})
	raw := "not\x1b]0;title\x07 today" + hidden + "\r\nFix: run 'x'" + strings.Repeat("y", 5000)
	for _, reason := range []string{raw, trplink.ReasonTokenStream + raw, trplink.ReasonPort + "\x1b[2J", trplink.ReasonTokenPort + "99999"} {
		got := explainRefusal("box:7878", &trplink.PeerError{Message: reason}).Error()
		if strings.ContainsAny(got, "\x1b\x07\r"+hidden) || len(got) > 600 || strings.Count(got, "\n") != 2 || !strings.Contains(got, "\nThe server says: ") || strings.Contains(got, "kill-server") {
			t.Errorf("%q shows:\n%q", reason[:min(len(reason), 60)], got)
		}
	}
	if got := explainRefusal("box", &trplink.TransferError{Msg: "no file\x1b[2J"}).Error(); got != "no file [2J" {
		t.Errorf("the failure of a copy shows as %q", got)
	}
	plain := &trplink.TransferError{Msg: "stat /x: no such file"}
	if got := explainRefusal("box", plain); got != error(plain) {
		t.Errorf("a plain failure of a copy changed to %v", got)
	}
	coded := &session.VerbCallError{Code: "unknown_session", Message: "no session"}
	if got := explainRefusal("box", coded); got != error(coded) {
		t.Errorf("a failure from the daemon changed to %v", got)
	}
	if explainRefusal("box", nil) != nil {
		t.Error("no error became one")
	}
}

// TestAFailedAttachOverTRPLeavesTheLocalDaemon: the daemon of a tuios connect
// runs on the server, so no advice is about the daemon of this machine.
func TestAFailedAttachOverTRPLeavesTheLocalDaemon(t *testing.T) {
	connectedRemote = "tuios://box:7878"
	t.Cleanup(func() { connectedRemote = "" })
	for _, err := range []error{errors.New("odd\x1b[2J"), &session.ProtocolMismatchError{}} {
		got := explainDialError(err).Error()
		if strings.Contains(got, "kill-server") || strings.Contains(got, "\x1b") || !strings.Contains(got, "box:7878") {
			t.Errorf("%T shows:\n%q", err, got)
		}
	}
}
