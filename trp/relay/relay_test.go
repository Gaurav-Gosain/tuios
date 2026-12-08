package relay

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

type testRelay struct {
	srv  *Server
	url  string
	pin  transport.Pin
	addr string
}

func newKey(t testing.TB) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func startRelay(t *testing.T, mod func(*Config), allow ...ed25519.PrivateKey) *testRelay {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "https://127.0.0.1:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port) + DefaultPath
	set := map[transport.NodeID]bool{}
	for _, k := range allow {
		set[NodeOf(k)] = true
	}
	cfg := Config{URL: url, Allow: func(n transport.NodeID) bool { return set[n] }}
	if mod != nil {
		mod(&cfg)
	}
	srv, err := NewServer(cfg)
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
	t.Cleanup(func() {
		srv.Restart(0, 0)
		_ = srv.Close()
	})
	return &testRelay{srv: srv, url: url, pin: id.Pin(), addr: ln.Addr().String()}
}

func (r *testRelay) dial(t *testing.T, key ed25519.PrivateKey, home bool) (*Client, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, ClientConfig{URL: r.url, Key: key, Home: home, Pin: r.pin, Build: "test"})
	if err == nil {
		t.Cleanup(func() { _ = c.Close() })
	}
	return c, err
}

func (r *testRelay) mustDial(t *testing.T, key ed25519.PrivateKey, home bool) *Client {
	t.Helper()
	c, err := r.dial(t, key, home)
	if err != nil {
		t.Fatalf("dial the relay: %v", err)
	}
	return c
}

func (r *testRelay) sendHello(t *testing.T, up *upgraded, h Hello) bool {
	t.Helper()
	defer up.nc.Close()
	if err := frame.NewWriter(up.nc).WriteFrame(TypeHello, h.Append(nil)); err != nil {
		t.Fatalf("write Hello: %v", err)
	}
	_ = up.nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	f, err := up.r.Next()
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Fatalf("the relay neither answered nor closed: %v", err)
		}
		return false
	}
	return f.Type == TypeWelcome
}

func (r *testRelay) upgrade(t *testing.T) *upgraded {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	up, err := upgrade(ctx, ClientConfig{URL: r.url, Pin: r.pin})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	return up
}

func waitEvent(t *testing.T, c *Client, kind EventKind) Event {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok {
				t.Fatalf("the connection ended while waiting for event %d: %v", kind, c.Err())
			}
			if ev.Kind == kind {
				return ev
			}
		case <-timer.C:
			t.Fatalf("no event %d within 5 s", kind)
		}
	}
}

func noPacket(t *testing.T, c *Client, within time.Duration) {
	t.Helper()
	timer := time.NewTimer(within)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-c.Events():
			if ok && ev.Kind == EventPacket {
				t.Fatalf("a packet from %s went through: %q", ev.Peer, ev.Packet)
			}
			if !ok {
				return
			}
		case <-timer.C:
			return
		}
	}
}
