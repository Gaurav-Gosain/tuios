package trpclient_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

type anyKey struct{}

func (anyKey) Authorize(ssh.PublicKey, net.Addr) (session.Principal, error) {
	return session.Principal{Fingerprint: "any"}, nil
}

// TestALateRefusalEndsTheClient: the server signs the client in and then
// closes the connection with a refusal, over QUIC and over TCP. An attach and
// a verb that wait get the reason, and the client does not connect again.
func TestALateRefusalEndsTheClient(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	for name, noQUIC := range map[string]bool{"quic": false, "tcp": true} {
		t.Run(name, func(t *testing.T) {
			id, err := transport.GenerateIdentity()
			if err != nil {
				t.Fatal(err)
			}
			ln, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{NoQUIC: noQUIC})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = ln.Shutdown() })
			var conns atomic.Int32
			go func() {
				for {
					c, err := ln.Accept(t.Context())
					if err != nil {
						return
					}
					if _, err := session.Accept(t.Context(), c, &session.ServerConfig{Authorizer: anyKey{}, Node: id.Node()}); err != nil {
						continue
					}
					conns.Add(1)
					time.AfterFunc(300*time.Millisecond, func() {
						_ = c.CloseWithError(session.CodeNotAllowed, trplink.ReasonSessions+". Close one")
					})
				}
			}()
			c, err := trpclient.Dial(t.Context(), trpclient.Options{Addr: ln.Addr().String(), Pin: id.Pin(), Signers: []ssh.Signer{signer}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			verb := make(chan error, 1)
			go func() {
				_, err := c.CallWithTimeout("list-sessions", nil, 5*time.Second)
				verb <- err
			}()
			nc, err := c.Attach()
			if err != nil {
				t.Fatal(err)
			}
			_ = nc.SetDeadline(time.Now().Add(5 * time.Second))
			_, attach := nc.Read(make([]byte, 1))
			for what, err := range map[string]error{"attach": attach, "verb": <-verb} {
				if pe, ok := errors.AsType[*trplink.PeerError](err); !ok || pe.Message != trplink.ReasonSessions+". Close one" {
					t.Errorf("the %s ended with %v", what, err)
				}
			}
			if n := conns.Load(); n != 1 {
				t.Errorf("the client connected %d times", n)
			}
		})
	}
}
