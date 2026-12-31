package reach

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"
)

type hostileRelay struct {
	Relay
	conns atomic.Int64
}

type hostilePeer struct {
	r    *frame.Reader
	mu   sync.Mutex
	w    *frame.Writer
	node transport.NodeID
	lane uint64
}

func (p *hostilePeer) send(typ frame.Type, body []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.w.WriteFrame(typ, body)
}

func startHostileRelay(t *testing.T, serve func(p *hostilePeer)) *hostileRelay {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{id.TLSCertificate()}, MinVersion: tls.VersionTLS13})
	if err != nil {
		t.Fatal(err)
	}
	h := &hostileRelay{Relay: Relay{URL: "https://" + ln.Addr().String() + relay.DefaultPath, Pin: id.Pin()}}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = nc.Close() }()
				br := bufio.NewReader(nc)
				if _, err := http.ReadRequest(br); err != nil {
					return
				}
				_, _ = io.WriteString(nc, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+relay.UpgradeProto+"\r\n\r\n")
				p := &hostilePeer{r: frame.NewReader(br), w: frame.NewWriter(nc)}
				f, err := p.r.Next()
				var hello relay.Hello
				if err != nil || hello.Decode(f.Body) != nil {
					return
				}
				p.node, p.lane = hello.Node, hello.Lane
				if p.send(relay.TypeWelcome, (&relay.Welcome{}).Append(nil)) != nil {
					return
				}
				h.conns.Add(1)
				serve(p)
			}()
		}
	}()
	return h
}

func hostileClient(t *testing.T, h *hostileRelay, logf func(string, ...any)) *PathConn {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Key: key, Relays: []Relay{h.Relay}, Logf: logf})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// TestHostileRestartTimes lets a relay ask for restarts at times that overflow,
// and at once. The peer must live, and it must not dial again and again.
func TestHostileRestartTimes(t *testing.T) {
	for name, ms := range map[string]uint64{
		"the largest time":      math.MaxUint64,
		"a time that overflows": math.MaxInt64 / 1_000_000 * 2,
		"no time":               0,
	} {
		t.Run(name, func(t *testing.T) {
			h := startHostileRelay(t, func(p *hostilePeer) {
				_ = p.send(relay.TypeRestarting, (&relay.Restarting{ReconnectInMS: ms}).Append(nil))
			})
			p := hostileClient(t, h, nil)
			<-time.After(2 * time.Second)
			if n := h.conns.Load(); n < 1 || n > 8 {
				t.Fatalf("the peer connected %d times in 2 s, want 1 to 8", n)
			}
			_ = p.Close()
		})
	}
}

// TestHostileHealthLines lets a relay send health lines as fast as it can. They
// must not fill the log of the peer.
func TestHostileHealthLines(t *testing.T) {
	sent := make(chan struct{})
	h := startHostileRelay(t, func(p *hostilePeer) {
		body := wireText(strings.Repeat("x", 250))
		for range 5000 {
			if p.send(relay.TypeHealth, body) != nil {
				return
			}
		}
		_ = p.send(relay.TypePeerGone, (&relay.PeerGone{Node: p.node}).Append(nil))
		_, _ = p.r.Next()
	})
	var lines atomic.Int64
	p := hostileClient(t, h, func(string, ...any) { lines.Add(1) })
	go func() {
		defer close(sent)
		for {
			ch := p.Changed()
			if _, ok := p.Gone(p.Node()); ok {
				return
			}
			select {
			case <-ch:
			case <-p.ctx.Done():
				return
			}
		}
	}()
	select {
	case <-sent:
	case <-time.After(10 * time.Second):
		t.Fatal("the peer did not read the lines")
	}
	if n := lines.Load(); n < 2 || n > 5 {
		t.Fatalf("5000 health lines wrote %d lines to the log, want 2 to 5", n)
	}
}

func wireText(s string) []byte {
	return append([]byte{0x0a, byte(len(s))&0x7f | 0x80, byte(len(s) >> 7)}, s...)
}

type relayedPackets struct {
	net.PacketConn
	in   chan packet
	peer atomic.Pointer[hostilePeer]
	as   transport.NodeID
	stop chan struct{}
	wake chan struct{}
	once sync.Once
}

func (c *relayedPackets) ReadFrom(b []byte) (int, net.Addr, error) {
	select {
	case p := <-c.in:
		return copy(b, p.data), p.from, nil
	case <-c.wake:
		return 0, nil, os.ErrDeadlineExceeded
	case <-c.stop:
		return 0, nil, net.ErrClosed
	}
}

func (c *relayedPackets) WriteTo(b []byte, _ net.Addr) (int, error) {
	if p := c.peer.Load(); p != nil {
		_ = p.send(relay.TypeRecv, (&relay.Packet{Peer: c.as, Packet: b}).Append(nil))
	}
	return len(b), nil
}

func (c *relayedPackets) LocalAddr() net.Addr { return NodeAddr{Node: c.as} }
func (c *relayedPackets) SetReadDeadline(t time.Time) error {
	if !t.IsZero() {
		c.once.Do(func() { close(c.wake) })
	}
	return nil
}
func (c *relayedPackets) SetDeadline(t time.Time) error { return c.SetReadDeadline(t) }
func (c *relayedPackets) SetReadBuffer(int) error       { return nil }
func (c *relayedPackets) SetWriteBuffer(int) error      { return nil }

// TestHostileRelayCannotStandInTheMiddle lets a relay answer in the place of the
// server, with a server of its own behind it. The client knows the server only by
// its node id, as on a first contact through a relay. The same rig with the key
// of the relay's own server connects, so the refusal comes from the key.
func TestHostileRelayCannotStandInTheMiddle(t *testing.T) {
	evil, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	real, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		node transport.NodeID
		want error
	}{
		{"the node id of the real server", real.Node(), transport.ErrPinMismatch},
		{"the node id of the relay's server", evil.Node(), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := transport.Listen("127.0.0.1:0", evil, transport.ListenOptions{NoTCP: true})
			if err != nil {
				t.Fatal(err)
			}
			middle := &relayedPackets{in: make(chan packet, 256), as: tc.node, stop: make(chan struct{}), wake: make(chan struct{})}
			t.Cleanup(func() { close(middle.stop); _ = ln.Shutdown() })
			if err := ln.ServePacket(middle); err != nil {
				t.Fatal(err)
			}
			h := startHostileRelay(t, func(p *hostilePeer) {
				middle.peer.Store(p)
				for {
					f, err := p.r.Next()
					if err != nil {
						return
					}
					var pk relay.Packet
					if f.Type == relay.TypeSend && pk.Decode(f.Body) == nil {
						middle.in <- packet{from: NodeAddr{Node: p.node, Lane: p.lane}, data: append([]byte(nil), pk.Packet...)}
					}
				}
			})
			paths := hostileClient(t, h, nil)
			pt := transport.NewPacketTransport(paths)
			t.Cleanup(func() { _ = pt.Close() })
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if err := paths.WaitUp(ctx); err != nil {
				t.Fatal(err)
			}
			c, err := (&transport.Dialer{Pin: tc.node.Pin()}).DialPacket(ctx, pt, NodeAddr{Node: tc.node})
			if c != nil {
				defer func() { _ = c.CloseWithError(0, "") }()
			}
			if tc.want == nil && err != nil {
				t.Fatalf("the rig does not carry a connection, so it proves nothing: %v", err)
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("the client got %v, want %v", err, tc.want)
			}
		})
	}
}

// TestPathsFloodIsPaced sends many Paths messages, each with addresses of
// another machine. The peer must not turn them into a flood of pings.
func TestPathsFloodIsPaced(t *testing.T) {
	p, _ := meetThroughRelay(t)
	victim, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = victim.Close() })
	p.home.usable = func(netip.Addr) bool { return true }
	port := uint32(victim.LocalAddr().(*net.UDPAddr).Port)
	var cands []msg.Candidate
	for i := range MaxCandidates {
		cands = append(cands, msg.Candidate{Ip: net.IPv4(127, 0, 0, byte(1+i)).To16(), Port: port})
	}
	start := time.Now()
	n := uint64(0)
	for time.Since(start) < time.Second {
		n++
		if err := p.hm.Answer((&msg.Paths{Generation: n, Candidates: cands}).AppendProto(nil)); err != nil {
			t.Fatal(err)
		}
	}
	p.home.mu.Lock()
	waiting := len(p.hm.sent)
	p.home.mu.Unlock()
	t.Logf("%d messages, %d pings", n, waiting)
	if waiting > 8*MaxCandidates {
		t.Fatalf("%d messages in a second made %d pings, want at most %d", n, waiting, 8*MaxCandidates)
	}
}
