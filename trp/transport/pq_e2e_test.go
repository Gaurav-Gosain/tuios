package transport

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"
)

func curveOf(t *testing.T, c Conn) tls.CurveID {
	t.Helper()
	switch c := c.(type) {
	case *quicConn:
		return c.c.ConnectionState().TLS.CurveID
	case *muxConn:
		return c.tls.ConnectionState().CurveID
	}
	t.Fatalf("no TLS state on %T", c)
	return 0
}

// Go's default already offers the hybrid, so the handshake alone cannot show
// that the pin is there. TestTLSConfigsPinTheHybrid checks the pin itself.
// GODEBUG=tlsmlkem=0 is no help: before Go 1.27 it also drops an explicit
// X25519MLKEM768 preference, and trp supports Go 1.26.
func TestTLSConfigsPinTheHybrid(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if got := id.serverTLS().CurvePreferences; len(got) == 0 || got[0] != tls.X25519MLKEM768 {
		t.Fatalf("server curve preferences = %v, want X25519MLKEM768 first", got)
	}
	if got := clientTLS(id.Pin(), "x", nil).CurvePreferences; len(got) != 1 || got[0] != tls.X25519MLKEM768 {
		t.Fatalf("client curve preferences = %v, want only X25519MLKEM768", got)
	}
}

func TestE2EKeyExchangeIsHybridPostQuantum(t *testing.T) {
	for _, cr := range carriers() {
		t.Run(cr.name, func(t *testing.T) {
			s := startEcho(t, ListenOptions{})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c, err := dialer(s, cr.quic, cr.tcp).Dial(ctx, s.l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseWithError(0, "")
			echo(t, c, 10)
			if got := curveOf(t, c); got != tls.X25519MLKEM768 {
				t.Fatalf("client key exchange = %v, want %v", got, tls.X25519MLKEM768)
			}
			var sc Conn
			select {
			case sc = <-s.conns:
			case <-ctx.Done():
				t.Fatal("the server saw no connection")
			}
			<-sc.HandshakeComplete()
			if got := curveOf(t, sc); got != tls.X25519MLKEM768 {
				t.Fatalf("server key exchange = %v, want %v", got, tls.X25519MLKEM768)
			}
		})
	}
}

func TestE2EClientRefusesAClassicalServer(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	cfg := id.serverTLS()
	cfg.CurvePreferences = []tls.CurveID{tls.X25519, tls.CurveP256, tls.CurveP384}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_ = nc.(*tls.Conn).Handshake()
				_ = nc.Close()
			}()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d := &Dialer{Pin: id.Pin(), NoQUIC: true}
	c, err := d.Dial(ctx, ln.Addr().String())
	if err == nil {
		_ = c.CloseWithError(0, "")
		t.Fatal("the client agreed to a classical key exchange")
	}
}

func TestE2EServerTakesAClassicalClient(t *testing.T) {
	s := startEcho(t, ListenOptions{})
	d := net.Dialer{Timeout: 10 * time.Second}
	tc, err := tls.DialWithDialer(&d, "tcp", s.l.Addr().String(), &tls.Config{
		NextProtos:         []string{ALPN},
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519},
		InsecureSkipVerify: true, //nolint:gosec // the test checks the key exchange, not the server key
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	if got := tc.ConnectionState().CurveID; got != tls.X25519 {
		t.Fatalf("key exchange = %v, want %v", got, tls.X25519)
	}
}
