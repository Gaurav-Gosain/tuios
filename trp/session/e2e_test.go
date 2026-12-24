package session

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
	"tuios.dev/trp/transport"
)

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func authorizedFile(t *testing.T, lines ...string) *AuthorizedKeys {
	t.Helper()
	p := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &AuthorizedKeys{Path: p}
}

func keyLine(s ssh.Signer, comment string) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey()))) + " " + comment
}

type rig struct {
	l       *transport.Listener
	id      *transport.Identity
	cfg     *ServerConfig
	results chan acceptResult
	addr    string
	conns   chan transport.Conn
}

type acceptResult struct {
	s   *ServerSession
	err error
}

func newRig(t *testing.T, cfg *ServerConfig, shim bool) *rig {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return newRigWithIdentity(t, cfg, shim, id)
}

func newRigWithIdentity(t *testing.T, cfg *ServerConfig, shim bool, id *transport.Identity) *rig {
	t.Helper()
	l, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{l: l, id: id, cfg: cfg, results: make(chan acceptResult, 16), addr: l.Addr().String(), conns: make(chan transport.Conn, 16)}
	if shim {
		prof := linkshim.Profile{Delay: 20 * time.Millisecond, Loss: 0.01}
		sh, err := linkshim.New(r.addr, prof, prof, 7)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sh.Close() })
		r.addr = sh.Addr()
	}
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
			r.conns <- c
			go func() {
				s, err := Accept(ctx, c, cfg)
				r.results <- acceptResult{s, err}
			}()
		}
	}()
	return r
}

func (r *rig) dial(t *testing.T, quic bool) transport.Conn {
	t.Helper()
	return r.dialWith(t, &transport.Dialer{Pin: r.id.Pin(), NoQUIC: !quic, NoTCP: quic})
}

func (r *rig) dialWith(t *testing.T, d *transport.Dialer) transport.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := d.Dial(ctx, r.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	return c
}

func (r *rig) next(t *testing.T) acceptResult {
	t.Helper()
	select {
	case res := <-r.results:
		return res
	case <-time.After(15 * time.Second):
		t.Fatal("the server never finished the handshake")
		return acceptResult{}
	}
}

func ctx10(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestE2EKeyProofOnEachCarrier(t *testing.T) {
	for _, quic := range []bool{true, false} {
		name := map[bool]string{true: "quic", false: "tcp"}[quic]
		t.Run(name, func(t *testing.T) {
			stranger, alice := newSigner(t), newSigner(t)
			cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice@laptop")), TokenKey: NewTokenKey()}
			r := newRig(t, cfg, true)
			c := r.dial(t, quic)
			cs, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{stranger, alice}})
			if err != nil {
				t.Fatalf("handshake: %v", err)
			}
			res := r.next(t)
			if res.err != nil {
				t.Fatalf("server: %v", res.err)
			}
			if res.s.Principal.Comment != "alice@laptop" || res.s.Principal.Fingerprint != ssh.FingerprintSHA256(alice.PublicKey()) {
				t.Fatalf("principal = %+v", res.s.Principal)
			}
			if !bytes.Equal(cs.Key.Marshal(), alice.PublicKey().Marshal()) {
				t.Fatal("the client reports another key than the one the server took")
			}
			if cs.ID != res.s.ID || cs.Resumed || len(cs.ResumeToken) == 0 {
				t.Fatalf("client session %x resumed=%v token=%d, server %x", cs.ID, cs.Resumed, len(cs.ResumeToken), res.s.ID)
			}
		})
	}
}

func TestE2EUnknownKeyIsRefused(t *testing.T) {
	alice, mallory := newSigner(t), newSigner(t)
	restricted := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t,
		keyLine(alice, "alice"),
		"command=\"/bin/true\" "+keyLine(restricted, "restricted"),
	), TokenKey: NewTokenKey()}
	r := newRig(t, cfg, false)
	for name, s := range map[string]ssh.Signer{"unknown": mallory, "restricted line": restricted} {
		t.Run(name, func(t *testing.T) {
			c := r.dial(t, true)
			_, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{s}})
			if !errors.Is(err, ErrRefused) {
				t.Fatalf("client: %v, want ErrRefused", err)
			}
		})
	}
	t.Run("control", func(t *testing.T) {
		c := r.dial(t, true)
		if _, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{alice}}); err != nil {
			t.Fatalf("the listed key was refused: %v", err)
		}
	})
}

// A proof made for one connection must not open another: the signed value
// is the TLS exporter of the connection.
func TestE2EProofDoesNotMoveToAnotherConnection(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newRig(t, cfg, false)
	for _, quic := range []bool{true, false} {
		a := r.dial(t, quic)
		b := r.dial(t, quic)
		<-a.HandshakeComplete()
		expA, err := a.ExportKeyingMaterial(ExporterLabel, nil, ExporterLen)
		if err != nil {
			t.Fatal(err)
		}
		sig, err := SignProof(alice, expA)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			c    transport.Conn
			want bool
		}{{b, false}, {a, true}} {
			ok := rawAuth(t, tc.c, sig)
			if ok != tc.want {
				t.Fatalf("quic=%v: proof accepted=%v, want %v", quic, ok, tc.want)
			}
		}
	}
}

func rawAuth(t *testing.T, c transport.Conn, sig []byte) bool {
	t.Helper()
	ctx := ctx10(t)
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	<-c.HandshakeComplete()
	open := StreamOpen{Family: uint32(frame.FamilyControl)}
	hello := Hello{Version: Version}
	a := Auth{Sig: sig}
	buf, _ := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
	buf, _ = frame.Append(buf, frame.TypeHello, hello.Append(nil))
	buf, _ = frame.Append(buf, frame.TypeAuth, a.Append(nil))
	if _, err := st.Write(buf); err != nil {
		t.Fatal(err)
	}
	_ = st.SetReadDeadline(time.Now().Add(10 * time.Second))
	f, err := frame.NewReader(st).Next()
	if err != nil {
		t.Fatal(err)
	}
	return f.Type == frame.TypeWelcome
}

func TestE2EResumeTokenIsBoundToTheKey(t *testing.T) {
	alice, bob := newSigner(t), newSigner(t)
	var now atomic.Int64
	now.Store(time.Now().UnixNano())
	cfg := &ServerConfig{
		Authorizer: authorizedFile(t, keyLine(alice, "alice"), keyLine(bob, "bob")),
		TokenKey:   NewTokenKey(),
		now:        func() time.Time { return time.Unix(0, now.Load()) },
	}
	r := newRig(t, cfg, false)
	first, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{alice}})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	cases := []struct {
		name    string
		signer  ssh.Signer
		advance time.Duration
		resumed bool
	}{
		{"same key", alice, time.Hour, true},
		{"other key", bob, time.Hour, false},
		{"expired", alice, TokenTTL + time.Minute, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now.Store(time.Now().Add(tc.advance).UnixNano())
			cs, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{tc.signer}, ResumeToken: first.ResumeToken})
			if err != nil {
				t.Fatal(err)
			}
			res := r.next(t)
			if res.err != nil {
				t.Fatal(res.err)
			}
			if cs.Resumed != tc.resumed || (cs.ID == first.ID) != tc.resumed || res.s.Resumed != tc.resumed {
				t.Fatalf("resumed=%v same id=%v, want %v", cs.Resumed, cs.ID == first.ID, tc.resumed)
			}
		})
	}
	now.Store(time.Now().UnixNano())
	forged := append([]byte(nil), first.ResumeToken...)
	forged[10] ^= 1
	cs, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{alice}, ResumeToken: forged})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	if cs.Resumed {
		t.Fatal("a forged token resumed the session")
	}
}

func TestE2EResumeNeedsAHeldSession(t *testing.T) {
	alice := newSigner(t)
	var held atomic.Bool
	held.Store(true)
	cfg := &ServerConfig{
		Authorizer: authorizedFile(t, keyLine(alice, "alice")),
		TokenKey:   NewTokenKey(),
		Held:       func(SessionID, Principal) bool { return held.Load() },
	}
	r := newRig(t, cfg, false)
	first, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{alice}})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	for _, want := range []bool{true, false} {
		held.Store(want)
		cs, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{alice}, ResumeToken: first.ResumeToken})
		if err != nil {
			t.Fatal(err)
		}
		res := r.next(t)
		if res.err != nil {
			t.Fatal(res.err)
		}
		if cs.Resumed != want || res.s.Resumed != want || (cs.ID == first.ID) != want {
			t.Fatalf("held=%v: resumed=%v same id=%v", want, cs.Resumed, cs.ID == first.ID)
		}
	}
}

func TestE2EEarlyDataCarriesOnlyReadOnlyVerbs(t *testing.T) {
	alice := newSigner(t)
	served := make(chan string, 16)
	cfg := &ServerConfig{
		Authorizer: authorizedFile(t, keyLine(alice, "alice")),
		TokenKey:   NewTokenKey(),
		EarlyVerbs: map[string]bool{"list-sessions": true},
		EarlyVerb: func(_ context.Context, _ Token, v *Verb) ([]byte, error) {
			served <- v.Name
			return []byte("[]"), nil
		},
	}
	r := newRig(t, cfg, false)
	d := &transport.Dialer{Pin: r.id.Pin(), NoTCP: true}
	verbs := []Verb{{ID: 1, Name: "list-sessions"}, {ID: 2, Name: "send-keys", Params: []byte("{}")}}

	cs, err := Handshake(ctx10(t), r.dialWith(t, d), &ClientConfig{Signers: []ssh.Signer{alice}, EarlyVerbs: verbs})
	if err != nil {
		t.Fatal(err)
	}
	res := r.next(t)
	if len(cs.EarlyResults) != 2 || cs.EarlyResults[0].Error != errNotEarly || res.s.EarlyVerbs != 0 {
		t.Fatalf("without a token: %+v", cs.EarlyResults)
	}
	sc := <-r.conns
	if sc.Used0RTT() {
		t.Fatal("the first connection used 0-RTT")
	}

	cs2, err := Handshake(ctx10(t), r.dialWith(t, d), &ClientConfig{Signers: []ssh.Signer{alice}, ResumeToken: cs.ResumeToken, EarlyVerbs: verbs})
	if err != nil {
		t.Fatal(err)
	}
	res = r.next(t)
	sc = <-r.conns
	if !sc.Used0RTT() {
		t.Fatal("the second connection did not use 0-RTT")
	}
	if len(cs2.EarlyResults) != 2 {
		t.Fatalf("early results: %+v", cs2.EarlyResults)
	}
	if got := cs2.EarlyResults[0]; got.ID != 1 || got.Error != "" || string(got.Result) != "[]" {
		t.Fatalf("read-only verb: %+v", got)
	}
	if got := cs2.EarlyResults[1]; got.ID != 2 || got.Error != errNotEarly {
		t.Fatalf("write verb: %+v", got)
	}
	if res.s.EarlyVerbs != 1 || len(served) != 1 || <-served != "list-sessions" {
		t.Fatal("the server ran a verb that is not on the early list")
	}
}

func TestE2EDefaultEarlyListRefusesSessionData(t *testing.T) {
	alice := newSigner(t)
	served := make(chan string, 16)
	cfg := &ServerConfig{
		Authorizer: authorizedFile(t, keyLine(alice, "alice")),
		TokenKey:   NewTokenKey(),
		EarlyVerb: func(_ context.Context, _ Token, v *Verb) ([]byte, error) {
			served <- v.Name
			return []byte("{}"), nil
		},
	}
	r := newRig(t, cfg, false)
	d := &transport.Dialer{Pin: r.id.Pin(), NoTCP: true}
	first, err := Handshake(ctx10(t), r.dialWith(t, d), &ClientConfig{Signers: []ssh.Signer{alice}})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	<-r.conns
	verbs := []Verb{{ID: 1, Name: "version"}, {ID: 2, Name: "capture-pane"}, {ID: 3, Name: "list-windows"}, {ID: 4, Name: "read-agent-messages"}}
	cs, err := Handshake(ctx10(t), r.dialWith(t, d), &ClientConfig{Signers: []ssh.Signer{alice}, ResumeToken: first.ResumeToken, EarlyVerbs: verbs})
	if err != nil {
		t.Fatal(err)
	}
	r.next(t)
	if sc := <-r.conns; !sc.Used0RTT() {
		t.Fatal("the connection did not use 0-RTT")
	}
	if len(cs.EarlyResults) != len(verbs) {
		t.Fatalf("early results: %+v", cs.EarlyResults)
	}
	if got := cs.EarlyResults[0]; got.Error != "" {
		t.Fatalf("version was refused: %+v", got)
	}
	for _, got := range cs.EarlyResults[1:] {
		if got.Error != errNotEarly {
			t.Fatalf("verb %d ran from early data: %+v", got.ID, got)
		}
	}
	if len(served) != 1 || <-served != "version" {
		t.Fatal("the server ran a verb that shows session data")
	}
}

type slowSigner struct {
	ssh.Signer
	delay time.Duration
}

func (s slowSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	time.Sleep(s.delay)
	return s.Signer.Sign(r, data)
}

// An ssh-agent confirm prompt or a hardware key touch delays the signature.
// A short delay must work; a prompt nobody answers must end in an error on
// both sides, not a hang.
func TestE2ESlowKeyPromptEndsCleanly(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey(), AuthTimeout: time.Second}
	r := newRig(t, cfg, false)
	if _, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{slowSigner{alice, 300 * time.Millisecond}}}); err != nil {
		t.Fatalf("a prompt answered in 300 ms failed: %v", err)
	}
	if res := r.next(t); res.err != nil {
		t.Fatal(res.err)
	}
	start := time.Now()
	_, err := Handshake(ctx10(t), r.dial(t, true), &ClientConfig{Signers: []ssh.Signer{slowSigner{alice, 30 * time.Second}}})
	if err == nil {
		t.Fatal("a prompt nobody answered got in")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the client waited %v for a prompt nobody answered", took)
	}
	if res := r.next(t); res.err == nil {
		t.Fatal("the server accepted a session with no proof")
	}
}
