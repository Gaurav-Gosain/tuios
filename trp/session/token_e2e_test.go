package session

import (
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

type tokenTable struct {
	mu     sync.Mutex
	scopes map[string][]string
	key    ssh.PublicKey
}

func (tt *tokenTable) AuthorizeToken(tok []byte, _ net.Addr) (Principal, error) {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	scopes, ok := tt.scopes[string(tok)]
	if !ok {
		return Principal{}, ErrTokenRefused
	}
	p := Principal{Token: string(tok), Scopes: scopes, Comment: "label of " + string(tok)}
	p.Key = tt.key
	return p, nil
}

func (tt *tokenTable) revoke(id string) {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	delete(tt.scopes, id)
}

// TestE2EAgentToken is a security boundary test of the agent token check in
// the handshake. Each refusal has a control that the same server accepts.
// The authorizer stub takes a token as the bytes of its id. A token whose
// record has no scope must be refused even though the authorizer knows it:
// default deny. A record with an empty scope, a scope over 64 bytes or over
// 64 scopes is refused too, since a client would fail to read its Welcome. A stub that puts a key on a token principal must be refused
// too.
func TestE2EAgentToken(t *testing.T) {
	alice := newSigner(t)
	tokens := &tokenTable{scopes: map[string][]string{
		"reader":  {"read"},
		"noscope": {},
		"empty":   {""},
		"long":    {strings.Repeat("s", 65)},
		"many":    slices.Repeat([]string{"read"}, 65),
	}}
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), Tokens: tokens, TokenKey: NewTokenKey()}
	r := newRig(t, cfg, false)

	for _, quic := range []bool{true, false} {
		name := "tcp"
		if quic {
			name = "quic"
		}
		t.Run("scoped token over "+name, func(t *testing.T) {
			cs, err := Handshake(ctx10(t), r.dial(t, quic), &ClientConfig{Token: []byte("reader")})
			if err != nil {
				t.Fatalf("the scoped token was refused: %v", err)
			}
			res := r.next(t)
			if res.err != nil {
				t.Fatal(res.err)
			}
			p := res.s.Principal
			if p.Token != "reader" || p.Key != nil || p.Fingerprint != "token:reader" || !slices.Equal(p.Scopes, []string{"read"}) {
				t.Fatalf("server principal = %+v", p)
			}
			if cs.Key != nil || !slices.Equal(cs.Scopes, []string{"read"}) {
				t.Fatalf("client: key %v scopes %v, want no key and [read]", cs.Key, cs.Scopes)
			}
		})
	}

	refused := func(t *testing.T, cfg *ClientConfig, why string) {
		t.Helper()
		c := r.dial(t, true)
		_, err := Handshake(ctx10(t), c, cfg)
		_ = c.CloseWithError(0, "")
		var tre *TokenRefusedError
		if !errors.As(err, &tre) || !errors.Is(err, ErrRefused) {
			t.Fatalf("client: %v, want a TokenRefusedError", err)
		}
		if !strings.Contains(tre.Reason, why) {
			t.Fatalf("reason %q does not say %q", tre.Reason, why)
		}
		if res := r.next(t); res.err == nil {
			t.Fatal("the server opened a session")
		}
	}
	t.Run("unknown token", func(t *testing.T) {
		refused(t, &ClientConfig{Token: []byte("forged")}, "does not accept this agent token")
	})
	t.Run("token without a scope", func(t *testing.T) {
		refused(t, &ClientConfig{Token: []byte("noscope")}, "no scope")
	})
	t.Run("scopes a client cannot read", func(t *testing.T) {
		for _, tok := range []string{"empty", "long", "many"} {
			refused(t, &ClientConfig{Token: []byte(tok)}, "a client cannot read")
		}
	})
	t.Run("token and keys given", func(t *testing.T) {
		cs, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Token: []byte("reader"), Signers: []ssh.Signer{alice}})
		if err != nil {
			t.Fatal(err)
		}
		r.next(t)
		if cs.Key != nil || cs.Scopes == nil {
			t.Fatal("the client proved a key when it had a token")
		}
	})
	t.Run("server without a token authorizer", func(t *testing.T) {
		bare := newRig(t, &ServerConfig{Authorizer: cfg.Authorizer, TokenKey: NewTokenKey()}, false)
		c := bare.dial(t, true)
		_, err := Handshake(ctx10(t), c, &ClientConfig{Token: []byte("reader")})
		_ = c.CloseWithError(0, "")
		var tre *TokenRefusedError
		if !errors.As(err, &tre) || !strings.Contains(tre.Reason, "does not accept agent tokens") {
			t.Fatalf("client: %v, want a refusal that names tokens", err)
		}
		bare.next(t)
	})
	t.Run("authorizer that sets a key", func(t *testing.T) {
		keyed := newRig(t, &ServerConfig{Authorizer: cfg.Authorizer, Tokens: &tokenTable{scopes: tokens.scopes, key: alice.PublicKey()}, TokenKey: NewTokenKey()}, false)
		c := keyed.dial(t, true)
		_, err := Handshake(ctx10(t), c, &ClientConfig{Token: []byte("reader")})
		_ = c.CloseWithError(0, "")
		if !errors.Is(err, ErrRefused) {
			t.Fatalf("client: %v, want a refusal", err)
		}
		keyed.next(t)
	})
	t.Run("sig and token in one Auth", func(t *testing.T) {
		c := r.dial(t, true)
		st, err := c.OpenStream(ctx10(t))
		if err != nil {
			t.Fatal(err)
		}
		<-c.HandshakeComplete()
		open := StreamOpen{Family: uint32(frame.FamilyControl)}
		hello := Hello{Version: Version}
		a := Auth{Sig: []byte("x"), Token: []byte("reader")}
		buf, _ := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
		buf, _ = frame.Append(buf, frame.TypeHello, hello.Append(nil))
		buf, _ = frame.Append(buf, frame.TypeAuth, a.Append(nil))
		if _, err := st.Write(buf); err != nil {
			t.Fatal(err)
		}
		if res := r.next(t); !errors.Is(res.err, ErrProtocol) {
			t.Fatalf("server: %v, want ErrProtocol", res.err)
		}
		if code := closeCode(t, c); code != CodeProtocol {
			t.Fatalf("close code %d, want PROTOCOL", code)
		}
	})
	t.Run("control: the key still works", func(t *testing.T) {
		if _, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{alice}}); err != nil {
			t.Fatal(err)
		}
		r.next(t)
	})
}

func closeCode(t *testing.T, c transport.Conn) uint64 {
	t.Helper()
	select {
	case <-c.Context().Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not close the connection")
	}
	var ce *transport.CloseError
	if !errors.As(transport.Cause(c), &ce) {
		t.Fatalf("close cause %v, want a close with a code", transport.Cause(c))
	}
	return ce.Code
}

// TestE2EAgentTokenResume checks the resume binding: a resume token of a
// token session resumes only with the same token, never with a key, and a
// revoked token cannot come back with its resume token.
func TestE2EAgentTokenResume(t *testing.T) {
	alice := newSigner(t)
	tokens := &tokenTable{scopes: map[string][]string{"a": {"read"}, "b": {"read"}}}
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), Tokens: tokens, TokenKey: NewTokenKey()}
	r := newRig(t, cfg, false)
	first, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Token: []byte("a")})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	keyFirst, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{alice}})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	for _, tc := range []struct {
		name    string
		cfg     *ClientConfig
		resumed bool
	}{
		{"same token", &ClientConfig{Token: []byte("a"), ResumeToken: first.ResumeToken}, true},
		{"other token", &ClientConfig{Token: []byte("b"), ResumeToken: first.ResumeToken}, false},
		{"key with a token session", &ClientConfig{Signers: []ssh.Signer{alice}, ResumeToken: first.ResumeToken}, false},
		{"token with a key session", &ClientConfig{Token: []byte("a"), ResumeToken: keyFirst.ResumeToken}, false},
		{"control: key with its own session", &ClientConfig{Signers: []ssh.Signer{alice}, ResumeToken: keyFirst.ResumeToken}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs, err := Handshake(ctx10(t), r.dial(t, true), tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if res := r.next(t); res.err != nil || res.s.Resumed != tc.resumed || cs.Resumed != tc.resumed {
				t.Fatalf("resumed = %v, want %v (server err %v)", cs.Resumed, tc.resumed, res.err)
			}
		})
	}
	t.Run("revoked token", func(t *testing.T) {
		tokens.revoke("a")
		c := r.dial(t, true)
		_, err := Handshake(ctx10(t), c, &ClientConfig{Token: []byte("a"), ResumeToken: first.ResumeToken})
		_ = c.CloseWithError(0, "")
		if !errors.Is(err, ErrRefused) {
			t.Fatalf("client: %v, want a refusal", err)
		}
		if res := r.next(t); res.err == nil {
			t.Fatal("a revoked token resumed its session")
		}
	})
}
