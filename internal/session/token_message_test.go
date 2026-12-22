package session

import "testing"

// TestATokenConnectionUsesTheClientProtocolOnlyWithAdmin: a connection that
// a token opened is held to the grants of the token for the client protocol
// too, also when no pane of the daemon has limited grants.
func TestATokenConnectionUsesTheClientProtocolOnlyWithAdmin(t *testing.T) {
	d, _ := startTestDaemon(t)
	cs := &connState{clientID: "token"}
	cs.tokenBound.Store(&tokenAuthority{label: "phone", grants: GrantRead})
	if verr := d.checkGrantMessage(cs, MsgAttach); verr == nil || verr.Code != ErrVerbForbidden {
		t.Errorf("attach with a read token = %v, want forbidden", verr)
	}
	cs.tokenBound.Store(&tokenAuthority{label: "phone", grants: GrantRead | GrantAdmin})
	if verr := d.checkGrantMessage(cs, MsgAttach); verr != nil {
		t.Errorf("attach with an admin token = %v, want no error", verr)
	}
}
