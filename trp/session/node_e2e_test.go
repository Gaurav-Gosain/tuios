package session

import (
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/transport"
)

// TestE2EWelcomeNodeMustGiveThePin is a security boundary test. A client
// that knows only a pin keeps the node id from Welcome, so a server must
// not be able to hand it a node id of another key: the client would then
// trust that key by its node id.
//
// What it must do, and how each check could pass wrongly:
//   - The node id of the server key passes and reaches ClientSession.Node.
//     A client that dropped every node id would fail this.
//   - The node id of another key closes the connection with
//     ErrNodeMismatch, on each carrier.
//   - A client with no pin keeps no node id, so a caller that forgets the
//     pin never stores an unchecked one.
//
// NEGATIVE CONTROL: with the node.Pin() check in Handshake removed, the
// "another key" case fails: the client keeps the other node id.
func TestE2EWelcomeNodeMustGiveThePin(t *testing.T) {
	alice := newSigner(t)
	other, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for _, quic := range []bool{true, false} {
		name := map[bool]string{true: "quic", false: "tcp"}[quic]
		t.Run(name+"/own key", func(t *testing.T) {
			cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
			id, err := transport.GenerateIdentity()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Node = id.Node()
			r := newRigWithIdentity(t, cfg, false, id)
			cs, err := Handshake(ctx10(t), r.dial(t, quic), &ClientConfig{Signers: []ssh.Signer{alice}, Pin: r.id.Pin()})
			if err != nil {
				t.Fatalf("handshake: %v", err)
			}
			if cs.Node != r.id.Node() {
				t.Fatalf("client node %s, want %s", cs.Node, r.id.Node())
			}
		})
		t.Run(name+"/another key", func(t *testing.T) {
			cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey(), Node: other.Node()}
			r := newRig(t, cfg, false)
			cs, err := Handshake(ctx10(t), r.dial(t, quic), &ClientConfig{Signers: []ssh.Signer{alice}, Pin: r.id.Pin()})
			if !errors.Is(err, ErrNodeMismatch) {
				t.Fatalf("client: session %+v, err %v, want ErrNodeMismatch", cs, err)
			}
		})
		t.Run(name+"/no pin", func(t *testing.T) {
			cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey(), Node: other.Node()}
			r := newRig(t, cfg, false)
			cs, err := Handshake(ctx10(t), r.dial(t, quic), &ClientConfig{Signers: []ssh.Signer{alice}})
			if err != nil {
				t.Fatalf("handshake: %v", err)
			}
			if !cs.Node.IsZero() {
				t.Fatalf("a client with no pin kept the node %s", cs.Node)
			}
		})
	}
}

// TestWelcomeLimits is a wire test of the limits in TRP.md section 5.2: a
// node or a relay key that is not 32 bytes, a fourth relay, a long relay URL
// and a ticket that is not 137 bytes are refused.
func TestWelcomeLimits(t *testing.T) {
	long := make([]byte, maxRelayURL+1)
	for i := range long {
		long[i] = 'a'
	}
	cases := map[string]Welcome{
		"node of 31 bytes":   {Node: make([]byte, 31)},
		"node of 33 bytes":   {Node: make([]byte, 33)},
		"four relays":        {Relays: []string{"a", "b", "c", "d"}},
		"relay URL too long": {Relays: []string{string(long)}},
		"ticket of 136":      {RelayTicket: make([]byte, 136)},
	}
	for name, w := range cases {
		var got Welcome
		if err := got.Decode(w.Append(nil)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v, want ErrMalformed", name, err)
		}
	}
	var h Hello
	if err := h.Decode((&Hello{RelayKey: make([]byte, 33)}).Append(nil)); !errors.Is(err, ErrMalformed) {
		t.Errorf("relay key of 33 bytes: %v, want ErrMalformed", err)
	}
	ok := Welcome{Node: make([]byte, 32), Relays: []string{"a", "b", "c"}, RelayTicket: make([]byte, 137)}
	var got Welcome
	if err := got.Decode(ok.Append(nil)); err != nil {
		t.Errorf("control: a Welcome at every limit: %v", err)
	}
}
