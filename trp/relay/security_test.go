package relay

import (
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// TestRelayProof holds the proof of the node key to one connection to one
// relay. Each case would let a party that saw a proof, or holds no key, act
// as the node.
func TestRelayProof(t *testing.T) {
	key := newKey(t)
	relayA := startRelay(t, nil, key)
	relayB := startRelay(t, nil, key)

	t.Run("a valid proof gets Welcome", func(t *testing.T) {
		up := relayB.upgrade(t)
		h := Hello{Node: NodeOf(key), Home: true}
		h.Sig = SignProof(key, up.url, up.binding)
		if !relayB.sendHello(t, up, h) {
			t.Fatal("a valid proof was refused, so the refusals below prove nothing")
		}
	})
	t.Run("forged proof", func(t *testing.T) {
		up := relayB.upgrade(t)
		h := Hello{Node: NodeOf(key)}
		h.Sig = SignProof(newKey(t), up.url, up.binding)
		if relayB.sendHello(t, up, h) {
			t.Fatal("the relay took a proof signed by another key")
		}
	})
	t.Run("proof replayed on another URL", func(t *testing.T) {
		up := relayB.upgrade(t)
		h := Hello{Node: NodeOf(key)}
		h.Sig = SignProof(key, relayA.url, up.binding)
		if relayB.sendHello(t, up, h) {
			t.Fatal("relay B took a proof made for the URL of relay A")
		}
	})
	t.Run("proof from another TLS session", func(t *testing.T) {
		first := relayB.upgrade(t)
		defer first.nc.Close()
		second := relayB.upgrade(t)
		h := Hello{Node: NodeOf(key)}
		h.Sig = SignProof(key, first.url, first.binding)
		if relayB.sendHello(t, second, h) {
			t.Fatal("the relay took a proof made for the exporter of another TLS session")
		}
	})
	if got := relayB.srv.Stats().ProofsRefused; got != 3 {
		t.Fatalf("proofs_refused is %d, want 3", got)
	}
}

// TestRelayProofBehindAProxy checks the challenge form: behind a proxy the
// relay cannot read the exporter, so the proof signs a challenge that is new
// on each connection.
func TestRelayProofBehindAProxy(t *testing.T) {
	key := newKey(t)
	r := startRelay(t, func(c *Config) { c.BehindProxy = true }, key)
	r.mustDial(t, key, true)

	first := r.upgrade(t)
	defer first.nc.Close()
	second := r.upgrade(t)
	if string(first.binding) == string(second.binding) {
		t.Fatal("two connections got the same challenge")
	}
	h := Hello{Node: NodeOf(key)}
	h.Sig = SignProof(key, first.url, first.binding)
	if r.sendHello(t, second, h) {
		t.Fatal("the relay took a proof for the challenge of another connection")
	}
}

// TestRelayHomeNeedsTheAllowList checks that only a node in the allow list
// homes. A stranger that homes would use the relay as free bandwidth.
func TestRelayHomeNeedsTheAllowList(t *testing.T) {
	allowed, stranger := newKey(t), newKey(t)
	r := startRelay(t, nil, allowed)
	r.mustDial(t, allowed, true)
	if _, err := r.dial(t, stranger, true); err == nil {
		t.Fatal("a node that is not in the allow list homed")
	}
	if st := r.srv.Stats(); st.HomesRefused != 1 || st.Homes != 1 {
		t.Fatalf("homes_refused %d homes %d, want 1 and 1", st.HomesRefused, st.Homes)
	}
	r.mustDial(t, stranger, false)
}

// TestRelayTickets checks each way a ticket can be wrong. The relay must
// refuse it, answer PeerGone, and pass no packet to the home.
func TestRelayTickets(t *testing.T) {
	home, client, other, unknown := newKey(t), newKey(t), newKey(t), newKey(t)
	r := startRelay(t, nil, home)
	h := r.mustDial(t, home, true)
	now := time.Now()

	cases := []struct {
		name   string
		ticket func() []byte
	}{
		{"ticket for another subject", func() []byte { return IssueTicket(home, NodeOf(other), now.Add(time.Hour)) }},
		{"expired ticket", func() []byte { return IssueTicket(home, NodeOf(client), now.Add(-time.Second)) }},
		{"unknown issuer", func() []byte { return IssueTicket(unknown, NodeOf(client), now.Add(time.Hour)) }},
		{"issuer swapped", func() []byte {
			b := IssueTicket(unknown, NodeOf(client), now.Add(time.Hour))
			issuer := NodeOf(home)
			copy(b[1:33], issuer[:])
			return b
		}},
		{"expiry raised", func() []byte {
			b := IssueTicket(home, NodeOf(client), now.Add(-time.Hour))
			binary.BigEndian.PutUint64(b[65:73], uint64(now.Add(time.Hour).Unix()))
			return b
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := r.mustDial(t, client, false)
			tk := tc.ticket()
			p, err := ParseTicket(tk)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.SendTicket(tk); err != nil {
				t.Fatal(err)
			}
			if ev := waitEvent(t, c, EventPeerGone); ev.Reason != GoneTicketRefused || ev.Peer != p.Issuer {
				t.Fatalf("PeerGone %s for %s, want ticket refused for the issuer", ev.Reason, ev.Peer)
			}
			if err := c.Send(NodeOf(home), []byte("let me in")); err != nil {
				t.Fatal(err)
			}
			noPacket(t, h, 300*time.Millisecond)
		})
	}

	t.Run("a valid ticket passes packets both ways", func(t *testing.T) {
		c := r.mustDial(t, client, false)
		if err := c.SendTicket(IssueTicket(home, NodeOf(client), now.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		if err := c.Send(NodeOf(home), []byte("ping")); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, h, EventPacket)
		if ev.Peer != NodeOf(client) || string(ev.Packet) != "ping" {
			t.Fatalf("home got %q from %s", ev.Packet, ev.Peer)
		}
		if err := h.Send(NodeOf(client), []byte("pong")); err != nil {
			t.Fatal(err)
		}
		if ev := waitEvent(t, c, EventPacket); string(ev.Packet) != "pong" {
			t.Fatalf("client got %q", ev.Packet)
		}
	})

	t.Run("a home cannot send to a peer that holds no ticket from it", func(t *testing.T) {
		o := r.mustDial(t, other, false)
		if err := h.Send(NodeOf(other), []byte("spam")); err != nil {
			t.Fatal(err)
		}
		if ev := waitEvent(t, h, EventPeerGone); ev.Peer != NodeOf(other) {
			t.Fatalf("PeerGone for %s", ev.Peer)
		}
		noPacket(t, o, 300*time.Millisecond)
	})
}

// TestRelayCapsConnectionsBeforeHello holds the lesson of the TRP security
// review: a peer that never sends RelayHello must not hold the relay. The
// relay caps connections per address and ends one with no Hello in time.
func TestRelayCapsConnectionsBeforeHello(t *testing.T) {
	r := startRelay(t, func(c *Config) {
		c.Limits.ConnsPerIP = 2
		c.Limits.HelloTimeout = 300 * time.Millisecond
	})
	a, b := r.upgrade(t), r.upgrade(t)
	defer a.nc.Close()
	defer b.nc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := upgrade(ctx, ClientConfig{URL: r.url, Pin: r.pin}); err == nil {
		t.Fatal("a third connection from one address was upgraded over a cap of 2")
	}
	for _, up := range []*upgraded{a, b} {
		_ = up.nc.SetReadDeadline(time.Now().Add(3 * time.Second))
		if _, err := up.r.Next(); err == nil {
			t.Fatal("the relay sent a frame before Hello")
		} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatal("the relay kept a connection with no Hello past the Hello timeout")
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		up, err := upgrade(ctx, ClientConfig{URL: r.url, Pin: r.pin})
		if err == nil {
			_ = up.nc.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the relay did not free its slots after the Hello timeout: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestRelayClientChecksThePin checks that a client refuses a relay whose
// TLS key does not give the pin.
func TestRelayClientChecksThePin(t *testing.T) {
	key := newKey(t)
	r := startRelay(t, nil)
	other := startRelay(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := Dial(ctx, ClientConfig{URL: r.url, Key: key, Pin: other.pin}); err == nil {
		t.Fatal("the client took a relay key that does not match the pin")
	}
}
