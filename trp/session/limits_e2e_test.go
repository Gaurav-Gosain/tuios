package session

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

type limitRig struct {
	l       *transport.Listener
	id      *transport.Identity
	pending atomic.Int32
	authed  atomic.Int32
	results chan error
}

func newLimitRig(t *testing.T, cfg *ServerConfig) *limitRig {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	r := &limitRig{l: l, id: id, results: make(chan error, 256)}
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
			r.pending.Add(1)
			go func() {
				defer r.pending.Add(-1)
				_, err := Accept(ctx, c, cfg)
				if err == nil {
					r.authed.Add(1)
				}
				select {
				case r.results <- err:
				default:
				}
			}()
		}
	}()
	return r
}

func (r *limitRig) dialer() *transport.Dialer {
	return &transport.Dialer{Pin: r.id.Pin(), NoQUIC: true}
}

func openControl(ctx context.Context, c transport.Conn) (transport.Stream, error) {
	st, err := c.OpenStream(ctx)
	if err != nil {
		return nil, err
	}
	open := StreamOpen{Family: uint32(frame.FamilyControl)}
	hello := Hello{Version: Version}
	buf, _ := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
	buf, _ = frame.Append(buf, frame.TypeHello, hello.Append(nil))
	_, err = st.Write(buf)
	return st, err
}

// A peer with no key must not make the server buffer megabytes per
// connection, and must not hold an unbounded number of connections. Each
// attacker connection sends Hello and then 1 MiB on 15 more streams. Before
// the limits, 20 such connections held 347 MiB.
func TestE2EPreAuthMemoryIsBounded(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newLimitRig(t, cfg)
	ctx := ctx10(t)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	const conns, extra = 20, 15
	junk := make([]byte, 1<<20)
	var keep []transport.Conn
	for range conns {
		c, err := r.dialer().Dial(ctx, r.l.Addr().String())
		if err != nil {
			continue
		}
		keep = append(keep, c)
		if _, err := openControl(ctx, c); err != nil {
			continue
		}
		for range extra {
			s, err := c.OpenStream(ctx)
			if err != nil {
				break
			}
			_ = s.SetWriteDeadline(time.Now().Add(2 * time.Second))
			_, _ = s.Write(junk)
		}
	}
	time.Sleep(2 * time.Second)
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	grew := int64(after.HeapInuse) - int64(before.HeapInuse)
	t.Logf("attacker connections dialed: %d, handshakes waiting: %d, heap grew by %d MiB", len(keep), r.pending.Load(), grew>>20)
	if got := r.pending.Load(); got > transport.DefaultMaxPendingPerHost {
		t.Errorf("the server holds %d handshakes from one address, want at most %d", got, transport.DefaultMaxPendingPerHost)
	}
	if grew > 32<<20 {
		t.Errorf("the heap grew by %d MiB before any key proof, want at most 32 MiB", grew>>20)
	}
	for _, c := range keep {
		_ = c.CloseWithError(0, "")
	}
	deadline := time.Now().Add(5 * time.Second)
	for r.pending.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	ctx = ctx10(t)
	start := time.Now()
	c, err := r.dialer().Dial(ctx, r.l.Addr().String())
	t.Logf("a real client dialed after the attack in %v", time.Since(start))
	if err != nil {
		t.Fatalf("a real client cannot dial after the attack: %v", err)
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	if _, err := Handshake(ctx, c, &ClientConfig{Signers: []ssh.Signer{alice}}); err != nil {
		t.Fatalf("a real client cannot connect after the attack: %v", err)
	}
}

// A flood of verbs before Auth ends the connection after MaxEarlyVerbs.
func TestE2EEarlyVerbFloodClosesTheConnection(t *testing.T) {
	cfg := &ServerConfig{Authorizer: authorizedFile(t), TokenKey: NewTokenKey()}
	r := newLimitRig(t, cfg)
	ctx := ctx10(t)
	c, err := r.dialer().Dial(ctx, r.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	st, err := openControl(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var buf []byte
	for i := range 200 {
		v := Verb{ID: uint64(i + 1), Name: "version"}
		buf, _ = frame.Append(buf, frame.TypeVerb, v.Append(nil))
	}
	_, _ = st.Write(buf)
	_ = st.SetReadDeadline(time.Now().Add(5 * time.Second))
	rd := frame.NewReader(st)
	answers := 0
	for {
		f, err := rd.Next()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
				t.Fatalf("the server still holds the connection after %d answers to verbs before Auth", answers)
			}
			break
		}
		if f.Type == frame.TypeVerbResult {
			answers++
		}
	}
	if answers > MaxEarlyVerbs {
		t.Errorf("the server answered %d verbs before Auth, want at most %d", answers, MaxEarlyVerbs)
	}
}

func isTimeout(err error) bool {
	var ne interface{ Timeout() bool }
	return errors.As(err, &ne) && ne.Timeout()
}

// A peer that never tries a key loses its slot after PreAuthTimeout, well
// before AuthTimeout.
func TestE2EPreAuthDeadline(t *testing.T) {
	cfg := &ServerConfig{Authorizer: authorizedFile(t), TokenKey: NewTokenKey(), AuthTimeout: 20 * time.Second, PreAuthTimeout: 300 * time.Millisecond}
	r := newLimitRig(t, cfg)
	ctx := ctx10(t)
	c, err := r.dialer().Dial(ctx, r.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	if _, err := openControl(ctx, c); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-r.results:
		if !errors.Is(err, errPreAuthTimeout) {
			t.Fatalf("the handshake ended with %v, want the pre-auth timeout", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the server still waits for a key proof after the pre-auth timeout")
	}
}

// After a burst of refused keys from one address, the listener refuses new
// connections from it for a back-off, and takes them again after it.
func TestE2ERefusedKeysBackOff(t *testing.T) {
	alice, mallory := newSigner(t), newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newLimitRig(t, cfg)
	ctx := ctx10(t)
	try := func(s ssh.Signer) error {
		c, err := r.dialer().Dial(ctx, r.l.Addr().String())
		if err != nil {
			return err
		}
		defer func() { _ = c.CloseWithError(0, "") }()
		_, err = Handshake(ctx, c, &ClientConfig{Signers: []ssh.Signer{s}})
		return err
	}
	for i := range 8 {
		if err := try(mallory); err == nil {
			t.Fatalf("try %d: an unknown key got in", i+1)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for r.pending.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := try(alice); err == nil {
		t.Fatal("a connection got in right after 8 refused keys from the same address")
	}
	time.Sleep(1100 * time.Millisecond)
	if err := try(alice); err != nil {
		t.Fatalf("the back-off did not end: %v", err)
	}
}
