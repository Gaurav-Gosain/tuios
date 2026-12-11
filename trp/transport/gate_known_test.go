package transport

import (
	"net"
	"testing"
	"time"
)

func tcpFrom(ip string) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: 40000} }

// TestAClientWithAKeyGetsInWhileNewAddressesHoldTheGate: 64 idle connections
// from 64 addresses held every slot before Admit, and a client with a key got
// no connection until they closed. Addresses that never proved a key must
// leave a share of the slots to addresses that did.
func TestAClientWithAKeyGetsInWhileNewAddressesHoldTheGate(t *testing.T) {
	g := newGate(64, 8)
	now := time.Unix(1_000_000, 0)
	g.now = func() time.Time { return now }

	first := g.enter(tcpFrom("192.0.2.1"))
	if first == nil {
		t.Fatal("setup: the client was refused on an empty gate")
	}
	first.end(true)

	held := 0
	for i := range 64 {
		if g.enter(tcpFrom(net.IPv4(198, 51, 100, byte(i+1)).String())) != nil {
			held++
		}
	}
	if held == 0 || held >= 64 {
		t.Fatalf("ASSERTION: new addresses hold %d of 64 slots, want fewer than 64", held)
	}
	if g.enter(tcpFrom("192.0.2.1")) == nil {
		t.Errorf("ASSERTION: the client that proved a key before was refused while %d new addresses held the gate", held)
	}
	if g.enter(tcpFrom("203.0.113.9")) != nil {
		t.Errorf("a new address got a slot from the share kept for known clients")
	}
}

// TestAKnownClientIsForgottenAfterAWeek: the share is for clients seen
// lately, so the list does not grow without end.
func TestAKnownClientIsForgottenAfterAWeek(t *testing.T) {
	g := newGate(64, 8)
	now := time.Unix(1_000_000, 0)
	g.now = func() time.Time { return now }
	g.enter(tcpFrom("192.0.2.1")).end(true)
	for i := range 48 {
		g.enter(tcpFrom(net.IPv4(198, 51, 100, byte(i+1)).String()))
	}
	now = now.Add(knownFor + time.Minute)
	if g.enter(tcpFrom("192.0.2.1")) != nil {
		t.Errorf("a client last seen more than a week ago took the known share")
	}
}
