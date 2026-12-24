package transport

import (
	"context"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
)

func newKnownRig(t *testing.T, room, clients int) *gateRig {
	t.Helper()
	r := newGateRig(room, newKnownStore(filepath.Join(t.TempDir(), "known")))
	t.Cleanup(r.store.saved.Wait)
	for i := range clients {
		r.enter(tcpFrom(knownClient(i)), true).end(true)
	}
	return r
}

func knownClient(i int) string { return net.IPv4(192, 0, 2, byte(i)).String() }

func (r *gateRig) unprovedPacket(from string) {
	if a := tcpFrom(from); !r.wantsRetry(a) {
		r.enterUnproved(a)
	}
}

// TestAnAddressOnAPacketHoldsNoPlace: anyone can write any address on a QUIC
// packet. Eight such packets took all places of a new address, and one packet
// for each known address took all places of the known ones.
func TestAnAddressOnAPacketHoldsNoPlace(t *testing.T) {
	for name, victims := range map[string][]string{
		"8 packets for one new address": {"203.0.113.5"},
		"a packet for each known address": func() (all []string) {
			for i := range maxKnown {
				all = append(all, knownClient(i))
			}
			return all
		}(),
	} {
		r := newKnownRig(t, 256, maxKnown)
		for range 5 {
			for _, from := range victims {
				for range 8 {
					r.unprovedPacket(from)
				}
			}
			if len(r.waiting)+len(r.known.waiting) != 0 || len(r.networks)+len(r.hosts)+len(r.known.hosts) != 0 {
				t.Fatalf("ASSERTION: %s: %d places are taken", name, len(r.waiting)+len(r.known.waiting))
			}
			for _, from := range victims {
				var held []*ticket
				for i := range 8 {
					c := r.enter(tcpFrom(from), i%2 == 0)
					if c == nil || c.isRestricted() {
						t.Fatalf("ASSERTION: %s: connection %d of %s was refused", name, i+1, from)
					}
					held = append(held, c)
				}
				for _, c := range held {
					c.end(true)
				}
			}
			r.at = r.at.Add(keepPlace)
		}
	}
}

// TestAnUnprovedAddressIsNotBlamed: wrong keys, silence and a replayed sign-in
// on a connection that did not prove its address say nothing about it.
func TestAnUnprovedAddressIsNotBlamed(t *testing.T) {
	r := newGateRig(0, nil)
	for range 2 * failBurst {
		c := r.enterUnproved(tcpFrom("203.0.113.5"))
		if c == nil {
			t.Fatal("setup: the first packet was refused")
		}
		c.recognize("a replayed pass")
		c.fail()
		c.end(false)
	}
	r.enterUnproved(tcpFrom("203.0.113.5")).end(true)
	if len(r.fails) != 0 || len(r.silent) != 0 || len(r.known.waiting) != 0 {
		t.Errorf("ASSERTION: the address has %d failures, %d silent ends and %d known places", len(r.fails), len(r.silent), len(r.known.waiting))
	}
	if r.store.has("203.0.113.5", r.at) {
		t.Error("ASSERTION: an address that did not prove itself is known")
	}
}

// TestAProvedAddressMeetsEveryRule: a connection that proves its address later
// gets the place, the back-off and the memory of one that proved it first.
func TestAProvedAddressMeetsEveryRule(t *testing.T) {
	r := newGateRig(0, nil)
	arrive := func(from string) (*ticket, func()) {
		shown := make(chan struct{})
		c := r.enterUnproved(tcpFrom(from))
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		c.proveAfter(shown, ctx)
		return c, func() {
			close(shown)
			c.isRestricted()
		}
	}

	c, prove := arrive("203.0.113.5")
	if prove(); len(r.waiting) != 1 || len(r.unproved) != 0 {
		t.Errorf("ASSERTION: a proved connection has %d places, and %d wait for a proof", len(r.waiting), len(r.unproved))
	}
	c.end(true)
	if !r.store.has("203.0.113.5", r.at) {
		t.Error("ASSERTION: the client that signed in is not known")
	}

	c, prove = arrive("203.0.113.6")
	if c.recognize("its session"); c.known {
		t.Error("ASSERTION: a pass on an unproved connection takes a known place")
	}
	if prove(); !c.known {
		t.Error("ASSERTION: the client with a pass has no known place after its proof")
	}

	for range failBurst {
		r.failLocked("203.0.113.7")
	}
	c, prove = arrive("203.0.113.7")
	if c.isRestricted() {
		t.Error("ASSERTION: an unproved connection meets the back-off")
	}
	if prove(); !c.isRestricted() {
		t.Error("ASSERTION: a connection in back-off may try a key after its proof")
	}
}

type mute struct{ *net.UDPConn }

func (m mute) capture(t *testing.T, dial func(ctx context.Context, addr string)) [][]byte {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go dial(ctx, m.LocalAddr().String())
	var packets [][]byte
	_ = m.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		b := make([]byte, 2048)
		n, err := m.Read(b)
		if err != nil {
			break
		}
		packets = append(packets, b[:n])
		_ = m.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	}
	if len(packets) == 0 {
		t.Fatal("setup: the client sent no packet")
	}
	return packets
}

type keptTokens chan *quic.ClientToken

func (k keptTokens) Put(_ string, token *quic.ClientToken) { k <- token }

func (k keptTokens) Pop(string) *quic.ClientToken {
	select {
	case token := <-k:
		return token
	default:
		return nil
	}
}

// TestAnOldTokenProvesNoAddress: QUIC gives each client a token that proves its
// address for a day. Someone who had the address once could write it on packets
// from anywhere else with that token.
func TestAnOldTokenProvesNoAddress(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	conf, tokens := quicConfig(), make(keptTokens, 8)
	conf.TokenStore = tokens
	first, err := quic.DialAddr(t.Context(), ln.Addr().String(), clientTLS(id.Pin(), "", nil), conf)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case token := <-tokens:
		tokens <- token
	case <-time.After(10 * time.Second):
		t.Fatal("setup: the server gave no token")
	}
	_ = first.CloseWithError(0, "")
	held := func() (places, unproved int) {
		ln.gate.mu.Lock()
		defer ln.gate.mu.Unlock()
		return len(ln.gate.waiting) + len(ln.gate.known.waiting), len(ln.gate.unproved)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if places, unproved := held(); places+unproved == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("setup: the first connection did not end")
		}
	}
	in, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	packets := mute{in}.capture(t, func(ctx context.Context, addr string) {
		_, _ = quic.DialAddr(ctx, addr, clientTLS(id.Pin(), "", nil), conf)
	})
	if len(tokens) != 0 {
		t.Fatal("setup: the second connection sent no token")
	}
	out, err := net.Dial("udp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	for _, p := range packets {
		_, _ = out.Write(p)
	}
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		places, unproved := held()
		if places != 0 {
			t.Fatalf("ASSERTION: packets with an old token hold %d places", places)
		}
		if unproved == 1 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("setup: the packets reached no gate")
		}
	}
}

// TestPacketsWithAnAddressKeepNobodyOut sends the first packets of many
// connections from the address of a client and never answers the server, as
// someone does who writes that address on packets.
func TestPacketsWithAnAddressKeepNobodyOut(t *testing.T) {
	for name, known := range map[string]bool{"a new address": false, "a known address": true} {
		id, err := GenerateIdentity()
		if err != nil {
			t.Fatal(err)
		}
		ln, err := Listen("127.0.0.1:0", id, ListenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ln.Shutdown() }()
		if known {
			ln.gate.store.add("127.0.0.1", time.Now())
		}
		go func() {
			for {
				c, err := ln.Accept(t.Context())
				if err != nil {
					return
				}
				go func() {
					s, err := c.AcceptStream(t.Context())
					if err != nil {
						return
					}
					Admit(c)
					_, _ = io.Copy(s, s)
					_ = s.CloseWrite()
				}()
			}
		}()
		out, err := net.Dial("udp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = out.Close() }()
		dial := func(ctx context.Context, addr string) {
			_, _ = (&Dialer{Pin: id.Pin(), NoTCP: true}).Dial(ctx, addr)
		}
		for range 12 {
			in, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range (mute{in}).capture(t, dial) {
				_, _ = out.Write(p)
			}
			_ = in.Close()
		}
		ln.gate.mu.Lock()
		held, unproved := len(ln.gate.waiting)+len(ln.gate.known.waiting), len(ln.gate.unproved)
		ln.gate.mu.Unlock()
		if held != 0 || unproved != 1 {
			t.Errorf("ASSERTION: %s: packets with no answer hold %d places and %d wait for a proof, want 0 and 1", name, held, unproved)
		}
		for carrier, d := range map[string]*Dialer{
			"QUIC": {Pin: id.Pin(), NoTCP: true},
			"TCP":  {Pin: id.Pin(), NoQUIC: true},
		} {
			for i := range 8 {
				c, err := d.dialOnce(t.Context(), ln.Addr().String())
				if err != nil {
					t.Fatalf("ASSERTION: %s: %s connection %d was refused: %v", name, carrier, i+1, err)
				}
				echo(t, c, 10)
				_ = c.CloseWithError(0, "")
			}
		}
	}
}
