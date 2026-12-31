package transport

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func tcpFrom(ip string) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: 40000} }

type gateRig struct {
	*gate
	at time.Time
}

func newGateRig(room int, store *knownStore) *gateRig {
	r := &gateRig{gate: newGate(room, 8, store), at: time.Now()}
	r.now = func() time.Time { return r.at }
	return r
}

func (r *gateRig) flood(d time.Duration, perSecond int, next func() string) {
	step := time.Second / time.Duration(perSecond)
	for end := r.at.Add(d); r.at.Before(end); r.at = r.at.Add(step) {
		r.enter(tcpFrom(next()), false)
	}
}

func (r *gateRig) signIn(addr string, delay time.Duration, perSecond int, next func() string) bool {
	for start := r.at; r.at.Sub(start) < BusyFor; {
		t := r.enter(tcpFrom(addr), false)
		if t != nil {
			r.flood(delay, perSecond, next)
			kept := !t.evicted
			t.end(kept)
			return kept
		}
		r.flood(250*time.Millisecond+rand.N(750*time.Millisecond), perSecond, next)
	}
	return false
}

func fillGate(l *Listener, age time.Duration) {
	l.gate.mu.Lock()
	l.gate.max = 1
	l.gate.mu.Unlock()
	t := l.gate.enter(tcpFrom("127.0.0.9"), true)
	l.gate.mu.Lock()
	defer l.gate.mu.Unlock()
	t.at = t.at.Add(-age)
}

func changing(network func(i int) (a, b byte)) func() string {
	i := 0
	return func() string {
		i++
		a, b := network(i)
		return net.IPv4(a, b, byte(i>>8), byte(i)).String()
	}
}

// TestAFirstTimeClientSignsInDuringAFlood: a client that needs up to two
// seconds for its key lost its place to newer connections, so none of 50 got
// in while 150 connections a second came from new addresses.
func TestAFirstTimeClientSignsInDuringAFlood(t *testing.T) {
	oneNetwork := func(int) (byte, byte) { return 127, 0 }
	manyNetworks := func(i int) (byte, byte) { return byte(20 + i%7), byte(i % 251) }
	for name, tc := range map[string]struct {
		perSecond int
		network   func(int) (byte, byte)
		delay     time.Duration
		least     int
	}{
		"150 a second, no delay":                      {150, oneNetwork, 0, 50},
		"150 a second, half a second":                 {150, oneNetwork, 500 * time.Millisecond, 50},
		"150 a second, two seconds":                   {150, oneNetwork, 2 * time.Second, 50},
		"5000 a second from one network, two seconds": {5000, func(int) (byte, byte) { return 20, 1 }, 2 * time.Second, 50},
		"1000 a second from 1757 networks":            {1000, manyNetworks, 2 * time.Second, 47},
	} {
		r := newGateRig(0, nil)
		next := changing(tc.network)
		r.flood(10*time.Second, tc.perSecond, next)
		in := 0
		for i := range 50 {
			r.flood(rand.N(time.Second), tc.perSecond, next)
			if r.signIn(net.IPv4(127, 0, 250, byte(i+1)).String(), tc.delay, tc.perSecond, next) {
				in++
			}
		}
		if in < tc.least {
			t.Errorf("ASSERTION: %s: %d of 50 clients signed in, want at least %d", name, in, tc.least)
		}
		if n := len(r.waiting); n > DefaultMaxPending {
			t.Errorf("ASSERTION: %s: the gate holds %d connections", name, n)
		}
	}
}

// TestAFirstTimeClientKeepsItsPlaceForFourSeconds: a flood on TCP alone filled
// the TCP half of the places in two seconds, and a crowd in the network of a
// client closed the client first, however new it was.
func TestAFirstTimeClientKeepsItsPlaceForFourSeconds(t *testing.T) {
	manyNetworks := func(i int) (byte, byte) { return byte(20 + i%7), byte(i % 251) }
	ownNetwork := func(int) (byte, byte) { return 198, 51 }
	for name, tc := range map[string]struct {
		room     int
		tcp      bool
		before   func(int) (byte, byte)
		after    func(int) (byte, byte)
		perWhole int
	}{
		"TCP from many networks":             {0, true, manyNetworks, manyNetworks, 250},
		"TCP from the network of the client": {0, true, manyNetworks, ownNetwork, 5000},
		"UDP from the network of the client": {0, false, manyNetworks, ownNetwork, 5000},
		"TCP to a small machine":             {256, true, manyNetworks, ownNetwork, 1000},
	} {
		r := newGateRig(tc.room, nil)
		from, tcp := changing(tc.before), tc.tcp
		flood := func(d time.Duration) {
			step := time.Second / time.Duration(tc.perWhole)
			for end := r.at.Add(d); r.at.Before(end); r.at = r.at.Add(step) {
				r.enter(tcpFrom(from()), tcp)
			}
		}
		getPlace := func(addr string) *ticket {
			for start := r.at; r.at.Sub(start) <= keepPlace; flood(time.Nanosecond) {
				if c := r.enter(tcpFrom(addr), tcp); c != nil {
					return c
				}
			}
			return nil
		}
		flood(10 * time.Second)
		for i := range 8 {
			c := getPlace(net.IPv4(198, 51, 250, byte(i)).String())
			if c == nil {
				t.Errorf("ASSERTION: %s: a client that dials before each connection of the flood got no place in %v", name, keepPlace)
				break
			}
			from = changing(tc.after)
			start := r.at
			flood(4*time.Second - time.Millisecond)
			if c.evicted {
				t.Errorf("ASSERTION: %s: a first-time client lost its place within %v", name, r.at.Sub(start))
				break
			}
			c.end(false)
			from = changing(tc.before)
			flood(rand.N(time.Second))
		}
	}
}

// TestAFewHostsShutNobodyOut: hosts that open new connections all the time
// kept every place young, and the listener refused every new client. A client
// that needs two seconds for its key must sign in beside them, also when it is
// in their network, while fewer networks than places take part.
func TestAFewHostsShutNobodyOut(t *testing.T) {
	for _, room := range []int{128, 256, DefaultMaxPending} {
		for _, hosts := range []int{1, 16, 64, 128} {
			for _, perSecond := range []int{256, 1000} {
				for kind, network := range map[string]func(i int) (byte, byte){
					"each in its own network": func(i int) (byte, byte) { return byte(20 + i%hosts), 1 },
					"in one network":          func(int) (byte, byte) { return 20, 1 },
					"beside the client":       func(int) (byte, byte) { return 198, 51 },
				} {
					if hosts >= room && kind == "each in its own network" {
						continue
					}
					where := strconv.Itoa(hosts) + " hosts " + kind + ", " + strconv.Itoa(perSecond) + " a second, room " + strconv.Itoa(room)
					r := newGateRig(room, nil)
					i := 0
					next := func() string {
						i++
						a, b := network(i)
						return net.IPv4(a, b, 1, byte(i%hosts)).String()
					}
					r.flood(8*time.Second, perSecond, next)
					in := 0
					for c := range 50 {
						r.flood(rand.N(time.Second), perSecond, next)
						if r.signIn(net.IPv4(198, 51, 100, byte(c+1)).String(), 2*time.Second, perSecond, next) {
							in++
						}
					}
					if in < 45 {
						t.Errorf("ASSERTION: %s: %d of 50 clients signed in", where, in)
					}
					if n := len(r.waiting); n > room {
						t.Errorf("ASSERTION: %s: the gate holds %d connections", where, n)
					}
				}
			}
		}
	}
}

// TestARefusedConnectionTakesNothing: connections that the listener refused
// used up the new connections of that second, so a client was refused while
// places were ready to be given.
func TestARefusedConnectionTakesNothing(t *testing.T) {
	r := newGateRig(256, nil)
	for i := range 256 {
		r.enter(tcpFrom(net.IPv4(byte(20+i%200), byte(i), 1, 1).String()), true)
	}
	r.at = r.at.Add(keepPlace - time.Millisecond)
	for i := range 1000 {
		if r.enter(tcpFrom(net.IPv4(220, byte(i), byte(i>>8), 1).String()), true) != nil {
			t.Fatal("ASSERTION: a new client took the place of one that has less than four seconds")
		}
	}
	r.at = r.at.Add(time.Millisecond)
	if r.enter(tcpFrom("198.51.100.7"), true) == nil {
		t.Error("ASSERTION: a client was refused after the places passed their four seconds")
	}
}

// TestASlowKnownClientTakesNoPlaceOfANewOne: six addresses that signed in
// before held 48 connections, and those counted against the places for
// first-time clients.
func TestASlowKnownClientTakesNoPlaceOfANewOne(t *testing.T) {
	r := newGateRig(64, nil)
	for i := range 6 {
		addr := net.IPv4(192, 0, 2, byte(i+1)).String()
		r.enter(tcpFrom(addr), false).end(true)
		for range 8 {
			if r.enter(tcpFrom(addr), false) == nil {
				t.Fatal("setup: a known client was refused")
			}
		}
	}
	if len(r.known.waiting) != 48 || len(r.waiting) != 0 {
		t.Errorf("ASSERTION: %d connections wait as known ones and %d as new ones, want 48 and 0", len(r.known.waiting), len(r.waiting))
	}
}

// TestAKnownClientSignsInDuringAFloodAfterARestart: the list of clients that
// signed in was lost at a restart.
func TestAKnownClientSignsInDuringAFloodAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trp", "known")
	before := newGateRig(0, newKnownStore(path))
	before.enter(tcpFrom("192.0.2.1"), false).end(true)
	before.store.saved.Wait()

	r := newGateRig(0, newKnownStore(path))
	next := changing(func(i int) (byte, byte) { return byte(20 + i%7), byte(i % 251) })
	r.flood(10*time.Second, 5000, next)
	for range 50 {
		if !r.signIn("192.0.2.1", 5*time.Second, 5000, next) {
			t.Fatal("ASSERTION: a client that signed in before the restart did not get in")
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("ASSERTION: the list has mode %v, want 0600", info.Mode().Perm())
	}
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen("127.0.0.1:0", id, ListenOptions{KnownPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if !l.gate.store.has("192.0.2.1", time.Now()) {
		t.Error("ASSERTION: a listener does not read the list")
	}
}

// TestTheListOfKnownAddressesTakesAnyFile: a broken, old or huge file gives
// what is good in it and never an error.
func TestTheListOfKnownAddressesTakesAnyFile(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) string { return " " + strconv.FormatInt(now.Add(d).Unix(), 10) + "\n" }
	var huge strings.Builder
	for i := range 5 * maxKnown {
		huge.WriteString(net.IPv4(10, 1, byte(i>>8), byte(i)).String() + at(0))
	}
	for name, tc := range map[string]struct {
		text string
		want int
	}{
		"empty":         {"", 0},
		"not a list":    {"\x00\xff{]\n\n192.0.2.1\n192.0.2.1 x\nhost 12\n", 0},
		"one long line": {strings.Repeat("a", 1<<20), 0},
		"expired":       {"192.0.2.1" + at(-knownFor-time.Hour), 0},
		"far ahead":     {"192.0.2.1" + at(1000*time.Hour), 0},
		"cut off":       {"192.0.2.1" + at(0) + "192.0.2.", 1},
		"huge":          {huge.String(), maxKnown},
	} {
		path := filepath.Join(t.TempDir(), "known")
		if err := os.WriteFile(path, []byte(tc.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if s := newKnownStore(path); len(s.seen) != tc.want {
			t.Errorf("ASSERTION: %s: %d addresses, want %d", name, len(s.seen), tc.want)
		}
	}
	if s := newKnownStore(t.TempDir()); len(s.seen) != 0 {
		t.Error("ASSERTION: a folder gave addresses")
	}
	s := newKnownStore("")
	for i := range 2 * maxKnown {
		s.add(net.IPv4(10, 1, byte(i>>8), byte(i)).String(), now.Add(time.Duration(i)*time.Second))
	}
	if len(s.seen) != maxKnown {
		t.Errorf("ASSERTION: the list grew to %d addresses", len(s.seen))
	}
}

func TestAKnownClientIsForgottenAfterAMonth(t *testing.T) {
	r := newGateRig(0, nil)
	r.enter(tcpFrom("192.0.2.1"), false).end(true)
	r.at = r.at.Add(knownFor + time.Minute)
	if ticket := r.enter(tcpFrom("192.0.2.1"), false); ticket.known {
		t.Error("ASSERTION: a client last seen more than 30 days ago took a place of a known one")
	}
}

// TestWrongKeysFromAKnownAddressMeetTheBackOff: an address that signed in once
// could try wrong keys for 30 days with no pause.
func TestWrongKeysFromAKnownAddressMeetTheBackOff(t *testing.T) {
	r := newGateRig(0, nil)
	r.enter(tcpFrom("192.0.2.1"), false).end(true)
	tried := 0
	for range 40 {
		if c := r.enter(tcpFrom("192.0.2.1"), false); c != nil {
			if !c.isRestricted() {
				tried++
				c.fail()
			}
			c.end(false)
		}
		r.at = r.at.Add(10 * time.Millisecond)
	}
	if tried != failBurst {
		t.Errorf("ASSERTION: a known address tried %d wrong keys, want %d", tried, failBurst)
	}
	r.at = r.at.Add(provePause)
	c := r.enter(tcpFrom("192.0.2.1"), false)
	if c == nil {
		t.Fatal("ASSERTION: a client with a resume token cannot connect from an address in back-off")
	}
	if c.recognize("session"); c.isRestricted() {
		t.Error("ASSERTION: a client with a resume token is held by the back-off")
	}
}

// TestOtherAddressesDoNotEndABackOff: failures from many other addresses
// removed the back-off of the first one.
func TestOtherAddressesDoNotEndABackOff(t *testing.T) {
	r := newGateRig(0, nil)
	for range 20 {
		r.failLocked("203.0.113.5")
	}
	r.at = r.at.Add(time.Second)
	for i := range 3 * gateMaxHosts {
		r.failLocked(net.IPv4(10, byte(i>>16), byte(i>>8), byte(i)).String())
	}
	if c := r.enter(tcpFrom("203.0.113.5"), false); c != nil && !c.isRestricted() {
		t.Error("ASSERTION: the back-off of an address ended early")
	}
	if len(r.fails) > gateMaxHosts {
		t.Errorf("ASSERTION: the gate keeps %d addresses that failed", len(r.fails))
	}
}

// TestAnAddressOverItsShareClosesOnlyItsOwn: a new connection of an address
// that had all it may have also closed one of another address.
func TestAnAddressOverItsShareClosesOnlyItsOwn(t *testing.T) {
	r := newGateRig(16, nil)
	var other []*ticket
	for i := range 8 {
		other = append(other, r.enter(tcpFrom(net.IPv4(198, 51, 100, byte(i+1)).String()), false))
	}
	for i := range 20 {
		if got := r.enter(tcpFrom("203.0.113.5"), false) != nil; got != (i < 8) {
			t.Fatalf("ASSERTION: connection %d of the address got a place: %v", i+1, got)
		}
	}
	r.at = r.at.Add(keepPlace)
	if r.enter(tcpFrom("203.0.113.5"), false) == nil {
		t.Error("ASSERTION: the address got no place of its own after four seconds")
	}
	for i, o := range other {
		if o.evicted {
			t.Errorf("ASSERTION: connection %d of another address was closed", i)
		}
	}
	if len(r.waiting) != 16 {
		t.Errorf("ASSERTION: %d connections wait, want 16", len(r.waiting))
	}
}

// TestAResumeTokenGivesAFewPlaces: copies of one token cannot take the places
// of the other known clients.
func TestAResumeTokenGivesAFewPlaces(t *testing.T) {
	r := newGateRig(0, nil)
	for i := range 40 {
		r.enter(tcpFrom(net.IPv4(198, 51, 100, byte(i+1)).String()), false).recognize("one session")
	}
	if len(r.known.waiting) != knownPerID || len(r.waiting) != 40-knownPerID {
		t.Errorf("ASSERTION: one token has %d places, want %d", len(r.known.waiting), knownPerID)
	}
}

type failingListener struct {
	net.Listener
	fails atomic.Int32
}

func (l *failingListener) Accept() (net.Conn, error) {
	if l.fails.Add(-1) >= 0 {
		return nil, &net.OpError{Op: "accept", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

// TestTheListenerSurvivesAFullDescriptorTable: one failed accept ended the TCP
// carrier until the server started again.
func TestTheListenerSurvivesAFullDescriptorTable(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fl := &failingListener{Listener: tcp}
	fl.fails.Store(3)
	l := &Listener{id: id, tl: fl, gate: newGate(0, 0, nil), conns: make(chan Conn, 1), done: make(chan struct{})}
	l.wg.Go(l.acceptTCP)
	defer func() { _ = l.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := (&Dialer{Pin: id.Pin(), NoQUIC: true}).Dial(ctx, tcp.Addr().String())
	if err != nil {
		t.Fatalf("ASSERTION: no connection after three failed accepts: %v", err)
	}
	_ = c.CloseWithError(0, "")
}

// TestADialWaitsForABusyServer: the client gave up at the first refusal.
func TestADialWaitsForABusyServer(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]*Dialer{"quic": {Pin: id.Pin(), NoTCP: true}, "tcp": {Pin: id.Pin(), NoQUIC: true}, "both": {Pin: id.Pin(), Failures: NewFailureCache("")}} {
		ln, err := Listen("127.0.0.1:0", id, ListenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ln.Shutdown() }()
		fillGate(ln, 3*time.Second)
		if _, err := d.dialOnce(t.Context(), ln.Addr().String()); !errors.Is(err, ErrDialRefused) {
			t.Errorf("ASSERTION: %s: a busy server gives %v, want ErrDialRefused", name, err)
		}
		c, err := d.Dial(t.Context(), ln.Addr().String())
		if err != nil {
			t.Fatalf("ASSERTION: %s: %v", name, err)
		}
		if d.Failures.Failed(ln.Addr().String()) {
			t.Errorf("ASSERTION: %s: a busy server is remembered as one with no QUIC", name)
		}
		_ = c.CloseWithError(0, "")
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
	if _, err := c.Write([]byte{22}); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatalf("the listener did not close a connection that sent no hello: %v", err)
	}
	fails := 0
	for end := time.Now().Add(5 * time.Second); fails == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		ln.gate.mu.Lock()
		if h := ln.gate.fails[hostKey(c.LocalAddr())]; h != nil {
			fails = h.fails
		}
		ln.gate.mu.Unlock()
	}
	if fails != 1 {
		t.Fatalf("ASSERTION: a stalled handshake counts %d failures for its address, want 1", fails)
	}
}

func TestABusyGateAsksQUICClientsToProveTheirAddress(t *testing.T) {
	g := newGate(8, 8, nil)
	other := tcpFrom("203.0.113.1")
	for i := range 8 {
		if g.wantsRetry(other) {
			t.Fatalf("ASSERTION: a gate with %d of 16 places taken asks for a QUIC Retry", i)
		}
		if from := tcpFrom(net.IPv4(198, 51, 100, byte(i+1)).String()); i%2 == 0 {
			g.enter(from, true)
		} else {
			g.enterUnproved(from)
		}
	}
	if !g.wantsRetry(other) {
		t.Error("ASSERTION: a gate with half of its places taken does not ask for a QUIC Retry")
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
	if _, err := idle.Write([]byte{22}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); !ln.gate.wantsRetry(ln.Addr()); time.Sleep(10 * time.Millisecond) {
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
