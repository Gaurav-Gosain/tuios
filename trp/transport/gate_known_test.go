package transport

import (
	"context"
	"io"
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

func TestAStalledTLSHandshakeCountsAsAFailure(t *testing.T) {
	old := tlsHandshakeTimeout
	tlsHandshakeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { tlsHandshakeTimeout = old })
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatalf("the listener did not close a connection that sent nothing: %v", err)
	}
	fails := 0
	for end := time.Now().Add(5 * time.Second); fails == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		ln.gate.mu.Lock()
		if h := ln.gate.hosts[hostKey(c.LocalAddr())]; h != nil {
			fails = h.fails
		}
		ln.gate.mu.Unlock()
	}
	if fails != 1 {
		t.Fatalf("ASSERTION: a stalled handshake counts %d failures for its address, want 1", fails)
	}
}

func TestABusyGateAsksQUICClientsToProveTheirAddress(t *testing.T) {
	g := newGate(8, 8)
	if g.busy() {
		t.Fatal("an empty gate is busy")
	}
	for i := range 4 {
		g.enter(tcpFrom(net.IPv4(198, 51, 100, byte(i+1)).String()))
	}
	if !g.busy() {
		t.Error("ASSERTION: a gate with half its slots pending does not ask for a QUIC Retry")
	}
}

func TestAQUICClientConnectsThroughARetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{MaxPending: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	idle, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idle.Close() }()
	for end := time.Now().Add(5 * time.Second); !ln.gate.busy(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the idle connection did not make the gate busy")
		}
	}
	go func() {
		for {
			if _, err := ln.Accept(ctx); err != nil {
				return
			}
		}
	}()
	c, err := (&Dialer{Pin: id.Pin(), NoTCP: true}).Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatalf("ASSERTION: a QUIC client did not connect while the gate asked for a Retry: %v", err)
	}
	_ = c.CloseWithError(0, "")
}
