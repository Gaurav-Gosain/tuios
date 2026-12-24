package transport

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"tuios.dev/trp/internal/linkshim"
)

type crowdOfHosts struct {
	room, hosts, places int
	addr                func(i int) string
	keep                time.Duration
}

func (h crowdOfHosts) attack(r *gateRig) (step func(time.Duration)) {
	held := make([]*ticket, h.hosts*h.places)
	tick := func() {
		for i, t := range held {
			if t != nil && !t.evicted && r.at.Sub(t.at) < h.keep {
				continue
			}
			if t != nil {
				t.end(false)
			}
			held[i] = r.enter(tcpFrom(h.addr(i%h.hosts)), true)
		}
	}
	return func(d time.Duration) {
		for end := r.at.Add(d); r.at.Before(end); r.at = r.at.Add(100 * time.Millisecond) {
			tick()
		}
	}
}

func clientsIn(r *gateRig, step func(time.Duration), addr func(i int) string) int {
	in := 0
	for i := range 50 {
		step(rand.N(time.Second))
		for start := r.at; r.at.Sub(start) < BusyFor; step(250*time.Millisecond + rand.N(750*time.Millisecond)) {
			t := r.enter(tcpFrom(addr(i)), true)
			if t == nil || t.isRestricted() {
				t.end(false)
				continue
			}
			if step(2 * time.Second); !t.evicted {
				in++
			}
			t.end(false)
			break
		}
	}
	return in
}

// TestAKnownAddressSignsInUnderEveryCrowd: a crowd that holds or renews every
// place, from anywhere and beside the client too, keeps out no address that
// signed in before, also after a restart of the server.
func TestAKnownAddressSignsInUnderEveryCrowd(t *testing.T) {
	ownNet := func(i int) string { return net.IPv4(198, 51, byte(1+i>>8), byte(i)).String() }
	manyNets := func(i int) string { return net.IPv4(byte(20+i%200), byte(i>>8), 1, byte(i)).String() }
	ownSite := func(i int) string { return fmt.Sprintf("2001:db8:42:%x::1", 0x100+i) }
	oneHost := func(int) string { return "2001:db8:42:1::1" }
	v4 := func(i int) string { return net.IPv4(198, 51, 250, byte(i+1)).String() }
	v6 := func(i int) string { return fmt.Sprintf("2001:db8:42:%x::7", 2+i) }
	for name, tc := range map[string]struct {
		crowd  crowdOfHosts
		client func(int) string
	}{
		"16 hosts":                       {crowdOfHosts{256, 16, 8, manyNets, 5 * time.Second}, v4},
		"64 hosts":                       {crowdOfHosts{256, 64, 8, manyNets, 5 * time.Second}, v4},
		"128 hosts":                      {crowdOfHosts{256, 128, 8, manyNets, 5 * time.Second}, v4},
		"1000 hosts that renew":          {crowdOfHosts{128, 1000, 1, manyNets, 3400 * time.Millisecond}, v4},
		"1000 hosts beside the client":   {crowdOfHosts{256, 1000, 1, ownNet, 3400 * time.Millisecond}, v4},
		"1000 IPv6 hosts beside it":      {crowdOfHosts{256, 1000, 1, ownSite, 3400 * time.Millisecond}, v6},
		"one IPv6 host in the same site": {crowdOfHosts{256, 1, 8, oneHost, 3400 * time.Millisecond}, v6},
	} {
		path := filepath.Join(t.TempDir(), "known")
		before := newGateRig(tc.crowd.room, newKnownStore(path))
		for i := range 50 {
			before.enter(tcpFrom(tc.client(i)), true).end(true)
		}
		before.store.saved.Wait()
		r := newGateRig(tc.crowd.room, newKnownStore(path))
		step := tc.crowd.attack(r)
		step(10 * time.Second)
		if in := clientsIn(r, step, tc.client); in != 50 {
			t.Errorf("ASSERTION: %s: %d of 50 known clients signed in", name, in)
		}
	}
}

// TestWrongKeysBesideAKnownAddressDoNotHoldIt: a machine in the same IPv6 site
// with keys that have no rights put the whole site in back-off.
func TestWrongKeysBesideAKnownAddressDoNotHoldIt(t *testing.T) {
	r := newGateRig(0, nil)
	r.enter(tcpFrom("2001:db8:42:2::7"), true).end(true)
	for range 20 {
		if c := r.enter(tcpFrom("2001:db8:42:1::1"), true); c != nil {
			c.fail()
			c.end(false)
		}
		r.at = r.at.Add(time.Second)
	}
	for range 5 {
		c := r.enter(tcpFrom("2001:db8:42:2::7"), true)
		if c == nil || c.isRestricted() {
			t.Fatal("ASSERTION: a known address is in the back-off of another address")
		}
		c.end(true)
	}
}

// TestAKnownAddressThatWaitsMustShowItIsThere: anyone can write the address of
// a known client on a QUIC packet, and eight such packets took all its places.
func TestAKnownAddressThatWaitsMustShowItIsThere(t *testing.T) {
	r := newGateRig(0, nil)
	r.enter(tcpFrom("192.0.2.1"), false).end(true)
	if r.wantsRetry(tcpFrom("192.0.2.1")) {
		t.Error("ASSERTION: the first connection of a known address takes one more round trip")
	}
	c := r.enter(tcpFrom("192.0.2.1"), false)
	if !r.wantsRetry(tcpFrom("192.0.2.1")) {
		t.Error("ASSERTION: a second connection of a known address does not have to show its address")
	}
	if r.wantsRetry(tcpFrom("192.0.2.2")) {
		t.Error("ASSERTION: another address must show itself too")
	}
	if c.end(false); r.wantsRetry(tcpFrom("192.0.2.1")) {
		t.Error("ASSERTION: the address must show itself with nothing waiting")
	}
}

// TestABusyAnswerIsAlwaysTryAgain: a busy server ended a connection with 0-RTT
// data, or one in the middle of its handshake, with an error that the client
// did not read as busy, so it gave up.
func TestABusyAnswerIsAlwaysTryAgain(t *testing.T) {
	s := startEcho(t, ListenOptions{NoTCP: true, MaxPending: 2})
	d := &Dialer{Pin: s.id.Pin(), NoTCP: true}
	first, err := d.Dial(t.Context(), s.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	echo(t, first, 10)
	_ = first.CloseWithError(0, "")
	s.l.gate.mu.Lock()
	s.l.gate.store = newKnownStore("")
	s.l.gate.mu.Unlock()
	fillGate(s.l, 0)
	c, err := d.dialOnce(t.Context(), s.l.Addr().String())
	if err == nil {
		select {
		case <-c.Context().Done():
			err = Cause(c)
		case <-time.After(10 * time.Second):
			t.Fatal("the busy server did not refuse the connection")
		}
	}
	if !errors.Is(err, ErrDialRefused) {
		t.Errorf("ASSERTION: a refused connection with 0-RTT data gives %v, want ErrDialRefused", err)
	}

	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	delay := linkshim.Profile{Delay: 200 * time.Millisecond}
	shim, err := linkshim.New(ln.Addr().String(), delay, delay, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = shim.Close() }()
	go func() {
		for t.Context().Err() == nil {
			ln.gate.mu.Lock()
			if len(ln.gate.waiting) > 0 {
				o := ln.gate.waiting[0]
				if o.shut != nil {
					ln.gate.evict(o)
					ln.gate.mu.Unlock()
					return
				}
			}
			ln.gate.mu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}
	}()
	d = &Dialer{Pin: id.Pin(), NoTCP: true}
	c, err = d.dialOnce(t.Context(), shim.Addr())
	if err == nil {
		select {
		case <-c.Context().Done():
			err = Cause(c)
		case <-time.After(10 * time.Second):
			t.Fatal("the server did not close the connection")
		}
	}
	if !errors.Is(err, ErrDialRefused) {
		t.Errorf("ASSERTION: a connection closed in its handshake gives %v, want ErrDialRefused", err)
	}
}

// TestAnOutdatedPlaceElsewhereIsFree: a few hosts beside the client held one
// place each, and the client was refused while places of other networks were
// long past their four seconds.
func TestAnOutdatedPlaceElsewhereIsFree(t *testing.T) {
	r := newGateRig(256, nil)
	for i := range 249 {
		r.enter(tcpFrom(net.IPv4(byte(20+i/8), 1, 1, 1).String()), true)
	}
	r.at = r.at.Add(10 * time.Second)
	for i := range 7 {
		r.enter(tcpFrom(net.IPv4(198, 51, 10, byte(i+1)).String()), true)
	}
	for i := range 50 {
		if r.enter(tcpFrom(net.IPv4(198, 51, 200, byte(i+1)).String()), true) == nil {
			t.Fatalf("ASSERTION: client %d was refused beside places that are 10 seconds old", i+1)
		}
	}
}

// TestHostsThatRenewKeepNobodyOut: a crowd closed each connection just before
// its four seconds and opened a new one, so it held every place for as long as
// it liked.
func TestHostsThatRenewKeepNobodyOut(t *testing.T) {
	for name, tc := range map[string]struct {
		crowd  crowdOfHosts
		client func(int) string
	}{
		"256 hosts beside the client": {
			crowdOfHosts{256, 256, 1, func(i int) string { return net.IPv4(198, 51, 1, byte(i)).String() }, 3400 * time.Millisecond},
			func(i int) string { return net.IPv4(198, 51, 250, byte(i+1)).String() },
		},
		"128 hosts, each in its own network": {
			crowdOfHosts{128, 128, 1, func(i int) string { return net.IPv4(byte(20+i), 1, 1, 1).String() }, 3400 * time.Millisecond},
			func(i int) string { return net.IPv4(198, 51, 250, byte(i+1)).String() },
		},
	} {
		r := newGateRig(tc.crowd.room, nil)
		step := tc.crowd.attack(r)
		step(10 * time.Second)
		if in := clientsIn(r, step, tc.client); in < 45 {
			t.Errorf("ASSERTION: %s: %d of 50 new clients signed in", name, in)
		}
	}
}

// TestALostRaceIsNoFailure: Dial starts both carriers and closes the slower
// one. Each one closed in its TLS handshake counted as a failure, so ten
// sessions at once put their own address in back-off.
func TestALostRaceIsNoFailure(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	for range 2 * failBurst {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = c.Write([]byte{22})
		_ = c.Close()
	}
	silent := func() int {
		ln.gate.mu.Lock()
		defer ln.gate.mu.Unlock()
		if len(ln.gate.waiting) > 0 {
			return 0
		}
		return len(ln.gate.silent)
	}
	for end := time.Now().Add(10 * time.Second); silent() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("setup: the connections did not end")
		}
	}
	ln.gate.mu.Lock()
	defer ln.gate.mu.Unlock()
	if f := ln.gate.fails["127.0.0.1"]; f != nil {
		t.Errorf("ASSERTION: closed handshakes count as %d failures of the address", f.fails)
	}
}

// TestTenSessionsOfAKnownAddressAllConnect: ten sessions from one address on a
// slow link closed each other in the handshake.
func TestTenSessionsOfAKnownAddressAllConnect(t *testing.T) {
	for _, round := range []time.Duration{400 * time.Millisecond, 800 * time.Millisecond} {
		id, err := GenerateIdentity()
		if err != nil {
			t.Fatal(err)
		}
		ln, err := Listen("127.0.0.1:0", id, ListenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ln.gate.store.add("127.0.0.1", time.Now())
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		go func() {
			for {
				c, err := ln.Accept(ctx)
				if err != nil {
					return
				}
				go func() {
					s, err := c.AcceptStream(ctx)
					if err != nil {
						return
					}
					if _, err := s.Read(make([]byte, 4)); err != nil {
						return
					}
					time.Sleep(300 * time.Millisecond)
					Admit(c)
					_, _ = s.Write([]byte("ok"))
				}()
			}
		}()
		delay := linkshim.Profile{Delay: round / 2}
		shim, err := linkshim.New(ln.Addr().String(), delay, delay, 7)
		if err != nil {
			t.Fatal(err)
		}
		connect := func() error {
			for start := time.Now(); ; {
				c, err := (&Dialer{Pin: id.Pin(), Failures: NewFailureCache("")}).Dial(ctx, shim.Addr())
				if err != nil {
					return err
				}
				defer func() { _ = c.CloseWithError(0, "") }()
				s, err := c.OpenStream(ctx)
				if err == nil {
					if _, err = s.Write([]byte("hi")); err == nil {
						_, err = s.Read(make([]byte, 4))
					}
				}
				if err == nil || !errors.Is(err, ErrDialRefused) || time.Since(start) > BusyFor || !BusyPause(ctx) {
					return err
				}
			}
		}
		var wg sync.WaitGroup
		for i := range 10 {
			wg.Go(func() {
				if err := connect(); err != nil {
					t.Error("ASSERTION: " + round.String() + ": session " + strconv.Itoa(i+1) + ": " + err.Error())
				}
			})
		}
		wg.Wait()
		cancel()
		_ = shim.Close()
		_ = ln.Shutdown()
	}
}
