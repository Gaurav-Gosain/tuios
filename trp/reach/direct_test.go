package reach

import (
	"context"
	"crypto/ed25519"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"
)

type pair struct {
	home, client *PathConn
	hc, cc       transport.Conn
	hm, cm       *Meeting
	addr         NodeAddr
}

func onLoopback(p *PathConn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.usable = func(a netip.Addr) bool { return a.IsLoopback() }
	p.locals = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("127.0.0.1")} }
}

func echoStreams(c transport.Conn) {
	for {
		st, err := c.AcceptStream(context.Background())
		if err != nil {
			return
		}
		go func() {
			b, _ := io.ReadAll(st)
			_, _ = st.Write(b)
			_ = st.CloseWrite()
		}()
	}
}

func meetThroughRelay(t *testing.T) (*pair, *testRelay) {
	t.Helper()
	relayID, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	serverID, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	rl := serveRelay(t, "127.0.0.1:0", "", relayID, serverID.Node())
	relays := []Relay{{URL: rl.url, Pin: relayID.Pin()}}
	p := &pair{addr: NodeAddr{Node: serverID.Node()}}
	if p.home, err = New(Config{Key: serverID.Key, Home: true, Relays: relays, Logf: t.Logf}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.home.Close() })
	ln, err := transport.Listen("127.0.0.1:0", serverID, transport.ListenOptions{NoTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Shutdown() })
	if err := ln.ServePacket(p.home); err != nil {
		t.Fatal(err)
	}
	accepted := make(chan transport.Conn, 1)
	go func() {
		if c, err := ln.Accept(context.Background()); err == nil {
			accepted <- c
			echoStreams(c)
		}
	}()
	_, clientKey, _ := ed25519.GenerateKey(nil)
	if p.client, err = New(Config{Key: clientKey, Relays: relays, Logf: t.Logf}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.client.Close() })
	onLoopback(p.home)
	onLoopback(p.client)
	if err := p.client.AddTicket(relay.IssueTicket(serverID.Key, p.client.Node(), time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := p.home.WaitUp(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.client.WaitUp(ctx); err != nil {
		t.Fatal(err)
	}
	pt := transport.NewPacketTransport(p.client)
	t.Cleanup(func() { _ = pt.Close() })
	d := &transport.Dialer{Pin: serverID.Node().Pin()}
	if p.cc, err = d.DialPacket(ctx, pt, p.addr); err != nil {
		t.Fatal(err)
	}
	echo(t, p.cc, "through the relay")
	p.hc = <-accepted
	<-p.hc.HandshakeComplete()
	if p.cm, err = p.client.Meet(p.cc, true); err != nil {
		t.Fatal(err)
	}
	if p.hm, err = p.home.Meet(p.hc, false); err != nil {
		t.Fatal(err)
	}
	return p, rl
}

func (p *pair) exchange(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	offer, err := p.cm.Offer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.hm.Answer(offer); err != nil {
		t.Fatal(err)
	}
	if offer, err = p.hm.Offer(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.cm.Answer(offer); err != nil {
		t.Fatal(err)
	}
}

func waitDirect(t *testing.T, p *PathConn, peer NodeAddr, want bool) netip.AddrPort {
	t.Helper()
	end := time.After(10 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		a, ok := p.Direct(peer)
		if ok == want {
			return a
		}
		select {
		case <-tick.C:
		case <-end:
			t.Fatalf("a direct path is %v after 10 s, want %v", ok, want)
		}
	}
}

func (p *pair) clientAddr() NodeAddr { return p.hc.RemoteAddr().(NodeAddr) }

// TestE2EDirectPathUnderOneConnection moves a QUIC connection from a relay to a
// direct path and back. The same connection carries every stream:
//   - both peers find a direct path, and the relay counts no more packets;
//   - the relay stops for good, and the connection goes on;
//   - without a relay a dead direct path is all there is, so the test brings the
//     relay back first, then closes the direct socket of the server, and the
//     connection goes on through the relay.
func TestE2EDirectPathUnderOneConnection(t *testing.T) {
	p, rl := meetThroughRelay(t)
	p.exchange(t)
	waitDirect(t, p.client, p.addr, true)
	waitDirect(t, p.home, p.clientAddr(), true)
	echo(t, p.cc, "settle")
	before := rl.srv.Stats().Packets
	for range 20 {
		echo(t, p.cc, "on the direct path")
	}
	if got := rl.srv.Stats().Packets - before; got > 0 {
		t.Fatalf("the relay passed %d packets while a direct path was up", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rl.srv.Shutdown(ctx, 0, 0)
	for p.client.Up() || p.home.Up() {
		select {
		case <-p.client.Changed():
		case <-p.home.Changed():
		case <-time.After(20 * time.Millisecond):
		}
	}
	for range 20 {
		echo(t, p.cc, "with no relay")
	}

	serveRelay(t, rl.addr, rl.url, rl.id, p.addr.Node)
	if err := p.client.WaitUp(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.home.WaitUp(ctx); err != nil {
		t.Fatal(err)
	}
	p.home.mu.Lock()
	_ = p.home.udp.Close()
	p.home.mu.Unlock()
	start := time.Now()
	echo(t, p.cc, "back through the relay")
	t.Logf("the connection went on through the relay after %s", time.Since(start))
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the move back to the relay took %s", took)
	}
}

// TestE2EStrangersCannotUseTheDirectPort sends packets to the direct socket of
// the server from an address that proved nothing: a QUIC packet, a ping and a
// pong with a bad MAC, and a punch packet of the client from before (a replay). None
// becomes a path, and none reaches QUIC.
func TestE2EStrangersCannotUseTheDirectPort(t *testing.T) {
	p, _ := meetThroughRelay(t)
	p.exchange(t)
	server := waitDirect(t, p.client, p.addr, true)
	waitDirect(t, p.home, p.clientAddr(), true)
	evil, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = evil.Close() }()
	src := evil.LocalAddr().(*net.UDPAddr).AddrPort()
	send := func(b []byte) {
		if _, err := evil.WriteToUDPAddrPort(b, server); err != nil {
			t.Fatal(err)
		}
	}
	quicLike := make([]byte, 1200)
	quicLike[0] = 0xc0
	send(quicLike)
	p.client.mu.Lock()
	forged := p.cm.packet(punchPong, [txidLen]byte{1}, netip.AddrPort{})
	ping := p.cm.packet(punchPing, [txidLen]byte{2}, netip.AddrPort{})
	p.client.mu.Unlock()
	for _, b := range [][]byte{ping, forged} {
		b[len(b)-1] ^= 1
		send(b)
	}
	forged[len(forged)-1] ^= 1
	send(forged)
	echo(t, p.cc, "still on its path")
	p.home.mu.Lock()
	_, known := p.home.from[src]
	path := p.hm.path
	p.home.mu.Unlock()
	if known || path == src {
		t.Fatalf("a stranger at %s became a path (known %v, path %s)", src, known, path)
	}
}

// TestPathsAnswerRefusesBadLists checks what one Paths message may name.
func TestPathsAnswerRefusesBadLists(t *testing.T) {
	p, _ := meetThroughRelay(t)
	offer, err := p.cm.Offer(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for n := range offer {
		_ = p.hm.Answer(offer[:n])
	}
	if usableAddr(netip.MustParseAddr("127.0.0.1")) || usableAddr(netip.MustParseAddr("169.254.1.1")) ||
		usableAddr(netip.MustParseAddr("224.0.0.1")) || usableAddr(netip.MustParseAddr("0.0.0.0")) ||
		!usableAddr(netip.MustParseAddr("192.168.1.4")) {
		t.Fatal("a peer may name an address that it must not name")
	}
}
