package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/transport"
)

type restartRig struct {
	l       *transport.Listener
	results chan acceptResult
}

func serveOn(t *testing.T, addr string, id *transport.Identity, cfg *ServerConfig) *restartRig {
	t.Helper()
	l, err := transport.Listen(addr, id, transport.ListenOptions{NoTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	r := &restartRig{l: l, results: make(chan acceptResult, 16)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		_ = l.Shutdown()
	})
	go func() {
		for {
			c, err := l.Accept(ctx)
			if err != nil {
				return
			}
			go func() {
				s, err := Accept(ctx, c, cfg)
				r.results <- acceptResult{s, err}
			}()
		}
	}()
	return r
}

func (r *restartRig) next(t *testing.T) acceptResult {
	t.Helper()
	select {
	case res := <-r.results:
		return res
	case <-time.After(15 * time.Second):
		t.Fatal("the server never finished the handshake")
		return acceptResult{}
	}
}

// TestE2EHandshakeAfterTheServerRestarts dials a server two times, so the
// client holds a TLS session ticket and sends its Hello as 0-RTT data. Then the
// server process "restarts": a new listener with the same key on the same port,
// which cannot read the ticket of the old one and refuses the 0-RTT data. The
// next Handshake of the same Dialer must still open a session.
func TestE2EHandshakeAfterTheServerRestarts(t *testing.T) {
	me := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(me, "me")), TokenKey: NewTokenKey()}
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	old := serveOn(t, "127.0.0.1:0", id, cfg)
	addr := old.l.Addr().String()
	d := &transport.Dialer{Pin: id.Pin(), NoTCP: true}
	dial := func() transport.Conn {
		t.Helper()
		c, err := d.Dial(ctx10(t), addr)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		t.Cleanup(func() { _ = c.CloseWithError(0, "") })
		return c
	}
	ccfg := &ClientConfig{Signers: []ssh.Signer{me}}
	for i, want0 := range []bool{false, true} {
		c := dial()
		if _, err := Handshake(ctx10(t), c, ccfg); err != nil {
			t.Fatalf("handshake %d with the old server: %v", i, err)
		}
		res := old.next(t)
		if res.err != nil {
			t.Fatal(res.err)
		}
		if got := res.s.Conn.Used0RTT(); got != want0 {
			t.Fatalf("CONTROL: handshake %d used 0-RTT = %v, want %v", i, got, want0)
		}
		time.Sleep(100 * time.Millisecond)
		_ = c.CloseWithError(0, "")
	}
	_ = old.l.Shutdown()

	fresh := serveOn(t, addr, id, cfg)
	c := dial()
	cs, err := Handshake(ctx10(t), c, ccfg)
	if err != nil {
		t.Fatalf("ASSERTION: no session after the server restarted: %v", err)
	}
	res := fresh.next(t)
	if res.err != nil {
		t.Fatalf("ASSERTION: the new server refused the client: %v", res.err)
	}
	if res.s.Conn.Used0RTT() {
		t.Fatal("CONTROL: the new server took 0-RTT data of a ticket of the old server")
	}
	if cs.ID != res.s.ID {
		t.Fatalf("session ids differ: client %x, server %x", cs.ID, res.s.ID)
	}
}

// TestE2EResumeNeedsAServerThatHoldsTheSession gives a server a valid resume
// token for a session that the server no longer has. The server must start a
// new session and must not say that it resumed.
//
// Mutant: with the Held check removed from accept, the "lost" case fails.
func TestE2EResumeNeedsAServerThatHoldsTheSession(t *testing.T) {
	me := newSigner(t)
	held := map[SessionID]bool{}
	var asked []SessionID
	var mu sync.Mutex
	cfg := &ServerConfig{
		Authorizer: authorizedFile(t, keyLine(me, "me")),
		TokenKey:   NewTokenKey(),
		Held: func(id SessionID, p Principal) bool {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, id)
			return held[id]
		},
	}
	r := newRig(t, cfg, false)
	first, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{me}})
	if err != nil {
		t.Fatal(err)
	}
	if res := r.next(t); res.err != nil || res.s.Resumed || first.Resumed {
		t.Fatalf("the first session: err %v, resumed %v", res.err, first.Resumed)
	}
	mu.Lock()
	none := len(asked) == 0
	mu.Unlock()
	if !none {
		t.Fatal("Held ran for a Hello with no token")
	}
	for _, tc := range []struct {
		name string
		held bool
	}{{"held", true}, {"lost", false}} {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			held[first.ID] = tc.held
			asked = nil
			mu.Unlock()
			cs, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{me}, ResumeToken: first.ResumeToken})
			if err != nil {
				t.Fatal(err)
			}
			res := r.next(t)
			if res.err != nil {
				t.Fatal(res.err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(asked) != 1 || asked[0] != first.ID {
				t.Fatalf("Held was asked %x, want one call for %x", asked, first.ID)
			}
			if cs.Resumed != tc.held || res.s.Resumed != tc.held || (cs.ID == first.ID) != tc.held || cs.ID != res.s.ID {
				t.Fatalf("ASSERTION: resumed: client %v server %v, same id %v, want %v", cs.Resumed, res.s.Resumed, cs.ID == first.ID, tc.held)
			}
		})
	}
}
