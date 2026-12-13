package session

import (
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A session lives on after the auth limit. The limit bounds the handshake,
// not the control stream that the handshake hands over.
func TestE2ESessionOutlivesAuthTimeout(t *testing.T) {
	for _, quic := range []bool{true, false} {
		name := map[bool]string{true: "quic", false: "tcp"}[quic]
		t.Run(name, func(t *testing.T) {
			alice := newSigner(t)
			limit := 300 * time.Millisecond
			cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey(), AuthTimeout: limit}
			r := newRig(t, cfg, false)
			c := r.dial(t, quic)
			cs, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{alice}})
			if err != nil {
				t.Fatalf("handshake: %v", err)
			}
			res := r.next(t)
			if res.err != nil {
				t.Fatalf("server: %v", res.err)
			}
			beat := 50 * time.Millisecond
			sc := ServerControl(res.s, beat)
			cc := ClientControl(cs, beat)
			t.Cleanup(func() { _ = sc.Close(); _ = cc.Close() })
			select {
			case <-sc.Done():
				t.Fatalf("the server ended the session after the auth limit: %v", sc.Err())
			case <-cc.Done():
				t.Fatalf("the client lost the session after the auth limit: %v", cc.Err())
			case <-time.After(4 * limit):
			}
		})
	}
}
