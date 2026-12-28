package session

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/transport"
)

// TestE2EAResumeTokenIsWorthTheKeyItNames: a resume token gives a client a
// place among the known ones, also after a restart of the server. It never signs
// the client in, and it is worth nothing once its key is gone.
func TestE2EAResumeTokenIsWorthTheKeyItNames(t *testing.T) {
	alice, mallory := newSigner(t), newSigner(t)
	auth := authorizedFile(t, keyLine(alice, "alice"))
	key := NewTokenKey()
	ask := make(chan bool, 8)
	cfg := func() *ServerConfig {
		return &ServerConfig{Authorizer: auth, TokenKey: key, Known: func(tok Token) bool {
			ok := auth.Holds(tok)
			ask <- ok
			return ok
		}}
	}
	sign := func(r *limitRig, who ssh.Signer, token []byte) (*ClientSession, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c, err := r.dialer().Dial(ctx, r.l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseWithError(0, "") })
		return Handshake(ctx, c, &ClientConfig{Signers: []ssh.Signer{who}, ResumeToken: token})
	}
	first, err := sign(newLimitRig(t, cfg()), alice, nil)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newLimitRig(t, cfg())
	if _, err := sign(restarted, alice, first.ResumeToken); err != nil || !<-ask {
		t.Fatalf("ASSERTION: the token of an authorized key is not known after a restart: %v", err)
	}
	if s, err := sign(restarted, mallory, first.ResumeToken); err == nil {
		t.Fatalf("ASSERTION: a stolen token signed in another key as %+v", s)
	}
	<-ask
	if err := os.WriteFile(auth.Path, []byte(keyLine(mallory, "mallory")), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]*limitRig{"at once": restarted, "after a restart": newLimitRig(t, cfg())} {
		if s, err := sign(r, alice, first.ResumeToken); err == nil {
			t.Fatalf("ASSERTION: %s: a removed key signed in with its token: %+v", name, s)
		}
		if <-ask {
			t.Errorf("ASSERTION: %s: the token of a removed key still counts as known", name)
		}
	}
}

// TestE2EWrongKeysStopAtTheBackOff: after eight wrong keys, an address cannot
// try the next one at once, also when it signed in before.
func TestE2EWrongKeysStopAtTheBackOff(t *testing.T) {
	alice, mallory := newSigner(t), newSigner(t)
	r := newLimitRig(t, &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()})
	sign := func(who ssh.Signer) error {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		c, err := r.dialer().Dial(ctx, r.l.Addr().String())
		if err != nil {
			return err
		}
		_, err = Handshake(ctx, c, &ClientConfig{Signers: []ssh.Signer{who}})
		_ = c.CloseWithError(0, "")
		<-r.results
		return err
	}
	if err := sign(alice); err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		if err := sign(mallory); !errors.Is(err, ErrRefused) {
			t.Fatalf("setup: wrong key %d got %v", i+1, err)
		}
	}
	if err := sign(mallory); !errors.Is(err, transport.ErrDialRefused) {
		t.Errorf("ASSERTION: the ninth wrong key got %v, want a busy server", err)
	}
}

// TestE2EEarlyDataDoesNotPassTheBackOff: a client that sends its Hello as 0-RTT
// data has not proved its address yet, so the server asks for the back-off once
// more before the first key.
func TestE2EEarlyDataDoesNotPassTheBackOff(t *testing.T) {
	alice, mallory := newSigner(t), newSigner(t)
	r := newRig(t, &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}, false)
	d := &transport.Dialer{Pin: r.id.Pin(), NoTCP: true}
	sign := func(who ssh.Signer) (transport.Conn, error) {
		c := r.dialWith(t, d)
		_, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{who}})
		if errors.Is(transport.Cause(c), transport.ErrDialRefused) {
			err = transport.ErrDialRefused
		}
		_ = c.CloseWithError(0, "")
		r.next(t)
		return <-r.conns, err
	}
	for i := range 8 {
		if _, err := sign(mallory); !errors.Is(err, ErrRefused) {
			t.Fatalf("setup: wrong key %d got %v", i+1, err)
		}
	}
	c, err := sign(mallory)
	if !c.Used0RTT() {
		t.Fatal("setup: the ninth connection sent no 0-RTT data")
	}
	if !errors.Is(err, transport.ErrDialRefused) {
		t.Errorf("ASSERTION: the ninth wrong key got %v, want a busy server", err)
	}
}
