package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
)

func TestQUICBindHostMatchesSip(t *testing.T) {
	for in, want := range map[string]string{"": "127.0.0.1", "localhost": "127.0.0.1", "127.0.0.1": "127.0.0.1", "::1": "::1", "[::1]": "::1", "0.0.0.0": "0.0.0.0"} {
		if got, err := quicBindHost(in); err != nil || got != want {
			t.Errorf("quicBindHost(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestPasswordServerTakesNoQUICConnection(t *testing.T) {
	access, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "localhost", port: "7681", randomPassword: true})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	port := startAccessServer(t, access)
	p, _ := strconv.Atoi(port)
	addr := "127.0.0.1:" + strconv.Itoa(p+1)

	var conns []*quic.Conn
	defer func() {
		for _, c := range conns {
			_ = c.CloseWithError(0, "")
		}
	}()
	for i := range 20 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		start := time.Now()
		c, err := quic.DialAddr(ctx, addr,
			&tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h3"}, MinVersion: tls.VersionTLS13}, //nolint:gosec // the test server's own certificate
			&quic.Config{HandshakeIdleTimeout: 3 * time.Second})
		cancel()
		if err == nil {
			conns = append(conns, c)
			t.Fatalf("connection %d: the QUIC handshake on %s finished with no password", i, addr)
		}
		var vn *quic.VersionNegotiationError
		if !errors.As(err, &vn) {
			t.Fatalf("connection %d: %v, want a version negotiation refusal", i, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("connection %d: the refusal took %v", i, d)
		}
	}
}
