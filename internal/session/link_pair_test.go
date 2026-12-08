package session

import (
	"bufio"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestAPairedKeyOpensOnlyTheTableOfItsPairing: tuios pair binds a key to
// the [hosts.NAME] table it writes with a pair id. A table that tuios hosts
// add, hosts setup, a hand edit or a later pairing writes under the same name
// carries another id or none, and the old key must not open the link through
// it. A key from before pair ids still opens a table that has none.
func TestAPairedKeyOpensOnlyTheTableOfItsPairing(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")

	list := func(pair string) map[string]any {
		t.Helper()
		conn, err := DialForLink(sp, federation.StreamOpen{From: "laptop"}, "phone", pair)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		vc := &verbConn{conn: conn, r: bufio.NewReader(conn)}
		return vc.call(t, `{"id":1,"verb":"list-sessions"}`)
	}

	d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"list"}, Pair: "OLDPAIRING"}})
	result(t, list("OLDPAIRING"))

	d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"list"}}})
	mustRefuse(t, list("OLDPAIRING"), ErrVerbForbidden, "a list from a paired key under a table tuios hosts add wrote later")

	d.SetLinkPolicies(map[string]config.HostConfig{"Phone": {Allow: []string{"list"}, Pair: "NEWPAIRING"}})
	mustRefuse(t, list("OLDPAIRING"), ErrVerbForbidden, "a list from a paired key under the table of a new pairing")
	mustRefuse(t, list(""), ErrVerbForbidden, "a list from a key with no pair id under a table that has one")
	result(t, list("NEWPAIRING"))

	d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"list"}}})
	result(t, list(""))
}

// TestDialForLinkDoesNotFallBackWhileTheDaemonDoesNotAccept: a daemon that
// accepts nothing for longer than the dial and hello timeouts is not a daemon
// from before link sockets. The proxy must not reach its main socket, where
// the link policy does not apply once the daemon accepts again.
func TestDialForLinkDoesNotFallBackWhileTheDaemonDoesNotAccept(t *testing.T) {
	if testing.Short() {
		t.Skip("waits past the link dial timeouts")
	}
	for _, c := range []struct{ name, pinned string }{{"pinned", "desk"}, {"named by the hub", ""}} {
		t.Run(c.name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			makeSessionWithWindow(t, d, "work")
			d.SetLinkPolicies(map[string]config.HostConfig{"desk": {Allow: []string{}}})
			d.pauseAccepting()
			resumed := make(chan struct{})
			go func() {
				time.Sleep(3*linkDialTimeout - time.Second)
				d.resumeAccepting()
				close(resumed)
			}()
			conn, err := DialForLink(sp, federation.StreamOpen{From: "desk"}, c.pinned, "")
			<-resumed
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
			vc := &verbConn{conn: conn, r: bufio.NewReader(conn)}
			resp := vc.call(t, `{"id":1,"verb":"list-sessions"}`)
			if resp["error"] == nil {
				t.Fatalf("ASSERTION: a link that may do nothing listed the sessions after the daemon accepted again: it was dialled on the main socket")
			}
		})
	}
}
