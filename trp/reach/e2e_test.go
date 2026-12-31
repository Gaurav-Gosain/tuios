package reach

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"

	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"
)

type testRelay struct {
	srv  *relay.Server
	ln   net.Listener
	url  string
	addr string
	id   *transport.Identity
}

func serveRelay(t *testing.T, addr, url string, id *transport.Identity, home transport.NodeID) *testRelay {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	if url == "" {
		url = "https://" + ln.Addr().String() + relay.DefaultPath
	}
	srv, err := relay.NewServer(relay.Config{URL: url, Allow: func(n transport.NodeID) bool { return n == home }})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = srv.Serve(tls.NewListener(ln, &tls.Config{
			Certificates: []tls.Certificate{id.TLSCertificate()},
			NextProtos:   []string{"http/1.1"},
			MinVersion:   tls.VersionTLS13,
		}))
	}()
	r := &testRelay{srv: srv, ln: ln, url: url, addr: ln.Addr().String(), id: id}
	t.Cleanup(func() { _ = srv.Close() })
	return r
}

func echo(t *testing.T, c transport.Conn, msg string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatalf("open a stream: %v", err)
	}
	_ = st.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := st.Write([]byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
	_ = st.CloseWrite()
	got, err := io.ReadAll(st)
	if err != nil || string(got) != msg {
		t.Fatalf("echo of %q: got %q, %v", msg, got, err)
	}
}

// TestE2EQUICThroughARelayAndItsRestart runs a TRP listener that homes on a
// relay and a client that reaches it by node id through the relay. A stream
// echoes, the relay restarts on the same address, and the same QUIC
// connection echoes again once both peers are back on the relay.
func TestE2EQUICThroughARelayAndItsRestart(t *testing.T) {
	relayID, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	serverID, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	serverKey := serverID.Key
	node := serverID.Node()
	rl := serveRelay(t, "127.0.0.1:0", "", relayID, node)
	relays := []Relay{{URL: rl.url, Pin: relayID.Pin()}}

	home, err := New(Config{Key: serverKey, Home: true, Relays: relays, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = home.Close() })
	ln, err := transport.Listen("127.0.0.1:0", serverID, transport.ListenOptions{NoTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Shutdown() })
	if err := ln.ServePacket(home); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept(context.Background())
			if err != nil {
				return
			}
			go func() {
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
			}()
		}
	}()

	_, clientKey, _ := ed25519.GenerateKey(nil)
	paths, err := New(Config{Key: clientKey, Relays: relays, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = paths.Close() })
	if err := paths.AddTicket(relay.IssueTicket(serverKey, paths.Node(), time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	pt := transport.NewPacketTransport(paths)
	t.Cleanup(func() { _ = pt.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := home.WaitUp(ctx); err != nil {
		t.Fatalf("the server never homed: %v", err)
	}
	if err := paths.WaitUp(ctx); err != nil {
		t.Fatalf("the client never reached the relay: %v", err)
	}
	d := &transport.Dialer{Pin: node.Pin()}
	c, err := d.DialPacket(ctx, pt, NodeAddr{Node: node})
	if err != nil {
		t.Fatalf("dial the node through the relay: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	if c.RemoteAddr().String() != node.String() {
		t.Fatalf("the remote address is %s, want the node id %s", c.RemoteAddr(), node)
	}
	echo(t, c, "first through the relay")
	if got := paths.Route(NodeAddr{Node: node}); got != rl.addr {
		t.Fatalf("the route to the node is %q, want the relay %s", got, rl.addr)
	}

	rl.srv.Restart(200*time.Millisecond, time.Minute)
	_ = rl.srv.Close()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for home.Up() || paths.Up() {
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("a peer still holds a connection to the relay that stopped")
		}
	}
	serveRelay(t, rl.addr, rl.url, relayID, node)
	if err := home.WaitUp(ctx); err != nil {
		t.Fatalf("the server never homed again: %v", err)
	}
	if err := paths.WaitUp(ctx); err != nil {
		t.Fatalf("the client never reached the relay again: %v", err)
	}
	echo(t, c, "second, after the relay restart")
}

// TestE2ENotHomedIsReported checks that a client learns from the relay that
// the node it sends to has no home there.
func TestE2ENotHomedIsReported(t *testing.T) {
	relayID, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	away, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	nobody := away.Node()
	rl := serveRelay(t, "127.0.0.1:0", "", relayID, nobody)
	_, clientKey, _ := ed25519.GenerateKey(nil)
	paths, err := New(Config{Key: clientKey, Relays: []Relay{{URL: rl.url, Pin: relayID.Pin()}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = paths.Close() })
	if err := paths.AddTicket(relay.IssueTicket(away.Key, paths.Node(), time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := paths.WaitUp(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := paths.WriteTo([]byte("hello"), NodeAddr{Node: nobody}); err != nil {
		t.Fatal(err)
	}
	for {
		ch := paths.Changed()
		if g, ok := paths.Gone(nobody); ok {
			if g.Reason != relay.GoneNotHomed {
				t.Fatalf("PeerGone %s, want not homed", g.Reason)
			}
			return
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal("no PeerGone for a node with no home")
		}
	}
}
