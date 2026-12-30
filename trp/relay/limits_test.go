package relay

import (
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

func (r *testRelay) dialLane(t *testing.T, key ed25519.PrivateKey, lane uint64) (*Client, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, ClientConfig{URL: r.url, Key: key, Lane: lane, Pin: r.pin})
	if err == nil {
		t.Cleanup(func() { _ = c.Close() })
	}
	return c, err
}

func within(t *testing.T, what string, ok func() bool) {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	end := time.After(10 * time.Second)
	for !ok() {
		select {
		case <-tick.C:
		case <-end:
			t.Fatalf("not within 10 s: %s", what)
		}
	}
}

// TestRelayMachineNeedsNoTicket checks the meaning of the allow list: a
// machine of the relay sends to a homed node with no ticket, and any other node
// does not.
func TestRelayMachineNeedsNoTicket(t *testing.T) {
	home, machine, stranger := newKey(t), newKey(t), newKey(t)
	r := startRelay(t, nil, home, machine)
	h := r.mustDial(t, home, true)
	c := r.mustDial(t, machine, false)
	if err := c.Send(NodeOf(home), 0, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, h, EventPacket); ev.Peer != NodeOf(machine) || string(ev.Packet) != "hello" {
		t.Fatalf("home got %q from %s", ev.Packet, ev.Peer)
	}
	s := r.mustDial(t, stranger, false)
	if err := s.Send(NodeOf(home), 0, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, s, EventPeerGone); ev.Reason != GoneTicketRefused {
		t.Fatalf("the stranger got %s, want ticket refused", ev.Reason)
	}
	noPacket(t, h, 200*time.Millisecond)
}

// TestRelayLanesKeepTheProcessesOfOneMachineApart runs two connections with one
// node key, as two tuios processes of one machine do. Each gets its own answer.
func TestRelayLanesKeepTheProcessesOfOneMachineApart(t *testing.T) {
	home, machine := newKey(t), newKey(t)
	r := startRelay(t, nil, home, machine)
	h := r.mustDial(t, home, true)
	var cs []*Client
	for lane := range uint64(2) {
		c, err := r.dialLane(t, machine, lane+1)
		if err != nil {
			t.Fatal(err)
		}
		cs = append(cs, c)
	}
	for i, c := range cs {
		if err := c.Send(NodeOf(home), 0, []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, h, EventPacket)
		if ev.Lane != uint64(i+1) {
			t.Fatalf("connection %d came with lane %d", i, ev.Lane)
		}
		if err := h.Send(ev.Peer, ev.Lane, ev.Packet); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range cs {
		if ev := waitEvent(t, c, EventPacket); len(ev.Packet) != 1 || ev.Packet[0] != byte(i) {
			t.Fatalf("connection %d got the answer %v", i, ev.Packet)
		}
	}
}

// TestRelayCapsTheConnectionsOfOneNode checks the limit for each node.
func TestRelayCapsTheConnectionsOfOneNode(t *testing.T) {
	machine, other := newKey(t), newKey(t)
	r := startRelay(t, func(c *Config) { c.Limits.ConnsPerNode = 2 }, machine, other)
	for lane := range uint64(2) {
		if _, err := r.dialLane(t, machine, lane+1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.dialLane(t, machine, 3); err == nil || !strings.Contains(err.Error(), "too many connections") {
		t.Fatalf("the third connection of one node: %v", err)
	}
	if _, err := r.dialLane(t, machine, 2); err != nil {
		t.Fatalf("a connection that takes the place of its own lane was refused: %v", err)
	}
	if _, err := r.dialLane(t, other, 1); err != nil {
		t.Fatalf("another node was refused: %v", err)
	}
}

// TestRelaySilentPeersTakeNoPlaces opens more silent connections than the relay
// has places for. A real peer still gets in, and the oldest silent ones end.
func TestRelaySilentPeersTakeNoPlaces(t *testing.T) {
	home := newKey(t)
	r := startRelay(t, func(c *Config) {
		c.Limits.MaxPending = 4
		c.Limits.ConnsPerIP = 100
		c.Limits.HelloTimeout = time.Minute
	}, home)
	var silent []net.Conn
	for range 20 {
		nc, err := net.Dial("tcp", r.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = nc.Close() }()
		silent = append(silent, nc)
	}
	r.mustDial(t, home, true)
	_ = silent[0].SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := silent[0].Read(make([]byte, 1)); err == nil {
		t.Fatal("the oldest silent connection got data")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("the oldest silent connection still holds its place")
	}
}

// TestRelayGuestsLeave checks that a node with no ticket does not stay.
func TestRelayGuestsLeave(t *testing.T) {
	r := startRelay(t, func(c *Config) { c.Limits.HelloTimeout = 300 * time.Millisecond })
	c := r.mustDial(t, newKey(t), false)
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a node with no ticket still holds a connection after 5 s")
	}
}

// TestRelayPacesAFlood sends far more than the rate of a node. The relay drops
// the rest, and a second node still gets every packet through.
func TestRelayPacesAFlood(t *testing.T) {
	home, loud, quiet := newKey(t), newKey(t), newKey(t)
	r := startRelay(t, func(c *Config) {
		c.Limits.BytesPerSecond, c.Limits.Burst = 10_000, 20_000
	}, home, loud, quiet)
	h := r.mustDial(t, home, true)
	var fromLoud, fromQuiet atomic.Int64
	go func() {
		for ev := range h.Events() {
			switch {
			case ev.Kind != EventPacket:
			case ev.Peer == NodeOf(loud):
				fromLoud.Add(1)
			default:
				fromQuiet.Add(1)
			}
		}
	}()
	l, q := r.mustDial(t, loud, false), r.mustDial(t, quiet, false)
	for range 1000 {
		if err := l.Send(NodeOf(home), 0, make([]byte, 1000)); err != nil {
			t.Fatal(err)
		}
	}
	for range 10 {
		if err := q.Send(NodeOf(home), 0, make([]byte, 1000)); err != nil {
			t.Fatal(err)
		}
	}
	within(t, "every packet of the quiet node", func() bool { return fromQuiet.Load() == 10 })
	within(t, "the relay read the flood", func() bool {
		st := r.srv.Stats()
		return st.DroppedRate+fromLoud.Load()+st.DroppedQueue >= 1000
	})
	if got := fromLoud.Load(); got > 100 {
		t.Fatalf("%d of 1000 packets of the flood went through at 10 kB/s", got)
	}
}

// TestRelayRateOutlivesTheConnection connects again after a flood. The node must
// not get a new burst for it.
func TestRelayRateOutlivesTheConnection(t *testing.T) {
	home, loud := newKey(t), newKey(t)
	r := startRelay(t, func(c *Config) { c.Limits.BytesPerSecond, c.Limits.Burst = 1000, 20_000 }, home, loud)
	h := r.mustDial(t, home, true)
	go func() {
		for range h.Events() {
		}
	}()
	for round := range 5 {
		c := r.mustDial(t, loud, false)
		for range 30 {
			if err := c.Send(NodeOf(home), 0, make([]byte, 1000)); err != nil {
				t.Fatal(err)
			}
		}
		within(t, "the relay read the packets", func() bool {
			st := r.srv.Stats()
			return st.Packets+st.DroppedRate+st.DroppedQueue == int64(30*(round+1))
		})
		_ = c.Close()
		within(t, "the client left", func() bool { return r.srv.Stats().Conns == 1 })
	}
	if got := r.srv.Stats().Packets; got > 40 {
		t.Fatalf("%d packets went through over 5 connections, want about 19 for one burst", got)
	}
}

// TestRelaySlowReaderCostsBoundedMemory homes with a peer that never reads. The
// relay drops its packets once the queue is full and serves the others.
func TestRelaySlowReaderCostsBoundedMemory(t *testing.T) {
	stuck, home, client := newKey(t), newKey(t), newKey(t)
	r := startRelay(t, func(c *Config) { c.Limits.QueueBytes = 64 << 10 }, stuck, home, client)
	up := r.upgrade(t)
	defer func() { _ = up.nc.Close() }()
	hello := Hello{Node: NodeOf(stuck), Home: true}
	hello.Sig = SignProof(stuck, up.url, up.binding)
	if err := frame.NewWriter(up.nc).WriteFrame(TypeHello, hello.Append(nil)); err != nil {
		t.Fatal(err)
	}
	within(t, "the stuck node homed", func() bool { return r.srv.Stats().Homes == 1 })
	h, c := r.mustDial(t, home, true), r.mustDial(t, client, false)
	var most int64
	for range 6000 {
		if err := c.Send(NodeOf(stuck), 0, make([]byte, 1300)); err != nil {
			t.Fatal(err)
		}
		most = max(most, r.srv.Stats().QueuedBytes)
	}
	within(t, "the relay dropped packets for the stuck node", func() bool {
		st := r.srv.Stats()
		most = max(most, st.QueuedBytes)
		return st.DroppedQueue > 0
	})
	if most > 64<<10 {
		t.Fatalf("%d bytes in the queues, over the limit of 64 KiB", most)
	}
	_ = up.nc.Close()
	within(t, "the queue of the stuck node is free", func() bool { return r.srv.Stats().QueuedBytes == 0 })
	if err := c.Send(NodeOf(home), 0, []byte("still here")); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, h, EventPacket); string(ev.Packet) != "still here" {
		t.Fatalf("the other home got %q", ev.Packet)
	}
}

// TestRelayEndsBrokenPeers sends frames that no peer may send. The relay ends
// each connection and counts it.
func TestRelayEndsBrokenPeers(t *testing.T) {
	machine := newKey(t)
	r := startRelay(t, nil, machine)
	huge := binary.AppendUvarint([]byte{byte(TypeSend)}, 1<<40)
	for i, bad := range [][]byte{
		huge,
		{byte(TypeSend), 0x81, 0x80, 0x01},
		encodeFrame(TypeSend, []byte{0xff, 0xff, 0xff}),
		encodeFrame(TypeRecv, nil),
		encodeFrame(TypeHello, nil),
		encodeFrame(TypeTicket, []byte("short")),
		encodeFrame(TypeSend, (&Packet{Peer: NodeOf(machine), Packet: make([]byte, MaxPacket+1)}).Append(nil)),
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			c := r.mustDial(t, machine, false)
			before := r.srv.Stats().ProtocolErrors
			if _, err := c.nc.Write(bad); err != nil {
				t.Fatal(err)
			}
			select {
			case <-c.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("the relay kept a peer that broke the protocol")
			}
			if got := r.srv.Stats().ProtocolErrors; got != before+1 {
				t.Fatalf("protocol_errors went from %d to %d", before, got)
			}
		})
	}
}

// TestRelayRemovedMachineLeaves takes a node out of the allow list while it is
// homed. The relay ends its home at the next keepalive.
func TestRelayRemovedMachineLeaves(t *testing.T) {
	home := newKey(t)
	var gone atomic.Bool
	r := startRelay(t, func(c *Config) {
		c.Limits.Keepalive = 200 * time.Millisecond
		c.Allow = func(n transport.NodeID) bool { return n == NodeOf(home) && !gone.Load() }
	})
	h := r.mustDial(t, home, true)
	select {
	case <-h.Done():
		t.Fatal("a machine in the allow list was sent away")
	case <-time.After(700 * time.Millisecond):
	}
	gone.Store(true)
	select {
	case <-h.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a machine that left the allow list is still homed")
	}
}

// TestRelayLogHasNoAddresses checks the log lines for the address of a peer,
// with and without LogAddrs, and the limit on the number of lines.
func TestRelayLogHasNoAddresses(t *testing.T) {
	for _, addrs := range []bool{false, true} {
		var mu sync.Mutex
		var lines []string
		r := startRelay(t, func(c *Config) {
			c.LogAddrs = addrs
			c.Limits.ConnsPerIP, c.Limits.DialsPerMinute = 1000, 1000
			c.Logf = func(format string, args ...any) {
				mu.Lock()
				lines = append(lines, fmt.Sprintf(format, args...))
				mu.Unlock()
			}
		})
		for range 100 {
			if _, err := r.dial(t, newKey(t), true); err == nil {
				t.Fatal("a stranger homed")
			}
		}
		mu.Lock()
		text, n := strings.Join(lines, "\n"), len(lines)
		mu.Unlock()
		if got := strings.Contains(text, "127.0.0.1"); got != addrs {
			t.Errorf("LogAddrs %v: an address in the log is %v:\n%s", addrs, got, text)
		}
		if n < 10 || n > 90 {
			t.Errorf("100 refused peers wrote %d lines, want 10 to 90", n)
		}
	}
}

// TestRelayBehindAProxyTakesOnlyTheProxy checks that a peer cannot go around
// the proxy and give an X-Forwarded-For of its own.
func TestRelayBehindAProxyTakesOnlyTheProxy(t *testing.T) {
	key := newKey(t)
	r := startRelay(t, func(c *Config) {
		c.BehindProxy = true
		c.ProxyNets = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	}, key)
	if _, err := r.dial(t, key, true); err == nil {
		t.Fatal("the relay took a connection from an address that is not the proxy")
	}
}

// TestRelaySourceKey checks what counts as one address: an IPv4 address, or a
// /56 of IPv6, which is what one customer holds.
func TestRelaySourceKey(t *testing.T) {
	for addr, want := range map[string]string{
		"192.0.2.7:4000":                "192.0.2.7",
		"[::ffff:192.0.2.7]:4000":       "192.0.2.7",
		"[2001:db8:1:2ff::1]:4000":      "2001:db8:1:200::/56",
		"2001:db8:1:200:ffff:ffff::1":   "2001:db8:1:200::/56",
		"not an address, but some text": "unknown",
		"":                              "unknown",
	} {
		if got := sourceKey(addr); got != want {
			t.Errorf("sourceKey(%q) is %q, want %q", addr, got, want)
		}
	}
}

type flakyListener struct {
	net.Listener
	fails atomic.Int64
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.fails.Add(-1) >= 0 {
		return nil, errors.New("accept: too many open files")
	}
	return l.Listener.Accept()
}

// TestRelayOutlivesAcceptErrors checks that a relay with no free file
// descriptors goes on when there are some again.
func TestRelayOutlivesAcceptErrors(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fl := &flakyListener{Listener: ln}
	fl.fails.Store(3)
	srv, err := NewServer(Config{URL: "https://relay.test/tuios/relay", BehindProxy: true})
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(fl) }()
	nc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nc.Close() }()
	_, _ = io.WriteString(nc, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	_ = nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	b := make([]byte, 12)
	if _, err := io.ReadFull(nc, b); err != nil || string(b) != "HTTP/1.1 426" {
		t.Fatalf("after failed accepts the relay said %q, %v", b, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(ctx, 0, 0)
	if err := <-served; err != nil {
		t.Fatalf("Serve ended with %v", err)
	}
}

// TestSTUN asks the STUN server of the relay for the address of a socket, and
// checks that it does not answer a request that is shorter than the answer.
func TestSTUN(t *testing.T) {
	srv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()
	go func() { _ = ServeSTUN(srv) }()
	c, err := net.DialUDP("udp", nil, srv.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	txid := [12]byte{1, 2, 3}
	short := STUNRequest([12]byte{9})[:stunHeader]
	short[3] = 0
	if _, err := c.Write(short); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(STUNRequest(txid)); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 1500)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := c.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	got, addr, ok := ParseSTUNAnswer(b[:n])
	if !ok || got != txid || addr.String() != c.LocalAddr().String() {
		t.Fatalf("the answer is %v %s %v, want %s", got, addr, ok, c.LocalAddr())
	}
	if n > stunMinimum {
		t.Fatalf("the answer of %d bytes is longer than the request", n)
	}
	for i := range n {
		ParseSTUNAnswer(b[:i])
	}
}
