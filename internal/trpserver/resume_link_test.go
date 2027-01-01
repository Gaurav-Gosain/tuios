package trpserver_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

type relay struct {
	target   string
	tcp      net.Listener
	udp      *net.UDPConn
	outage   atomic.Bool
	blockUDP atomic.Bool
	frozen   atomic.Int64
	made     atomic.Int64

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	flows map[string]*net.UDPConn
}

func newRelay(t *testing.T, target string) *relay {
	t.Helper()
	r := &relay{target: target, conns: map[net.Conn]struct{}{}, flows: map[string]*net.UDPConn{}}
	for range 20 {
		tl, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ua, _ := net.ResolveUDPAddr("udp", tl.Addr().String())
		uc, err := net.ListenUDP("udp", ua)
		if err != nil {
			_ = tl.Close()
			continue
		}
		r.tcp, r.udp = tl, uc
		break
	}
	if r.tcp == nil {
		t.Fatal("no port free for both UDP and TCP")
	}
	t.Cleanup(r.close)
	go r.serveTCP()
	go r.serveUDP()
	return r
}

func (r *relay) addr() string { return r.tcp.Addr().String() }

func (r *relay) close() {
	_ = r.tcp.Close()
	_ = r.udp.Close()
	r.cut()
	r.mu.Lock()
	for _, f := range r.flows {
		_ = f.Close()
	}
	r.mu.Unlock()
}

func (r *relay) cut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for c := range r.conns {
		_ = c.Close()
	}
	clear(r.conns)
}

func (r *relay) serveTCP() {
	for {
		c, err := r.tcp.Accept()
		if err != nil {
			return
		}
		if r.outage.Load() {
			_ = c.Close()
			continue
		}
		up, err := net.Dial("tcp", r.target)
		if err != nil {
			_ = c.Close()
			continue
		}
		r.mu.Lock()
		r.conns[c], r.conns[up] = struct{}{}, struct{}{}
		r.mu.Unlock()
		id := r.made.Add(1)
		pipe := func(dst, src net.Conn) {
			buf := make([]byte, 32<<10)
			for {
				n, err := src.Read(buf)
				if n > 0 && !r.outage.Load() && id > r.frozen.Load() {
					if _, werr := dst.Write(buf[:n]); werr != nil {
						break
					}
				}
				if err != nil {
					break
				}
			}
			_ = dst.Close()
			_ = src.Close()
		}
		go pipe(up, c)
		go pipe(c, up)
	}
}

func (r *relay) dropUDP() bool { return r.outage.Load() || r.blockUDP.Load() }

func (r *relay) serveUDP() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := r.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if r.dropUDP() {
			continue
		}
		r.mu.Lock()
		f := r.flows[from.String()]
		if f == nil {
			ta, _ := net.ResolveUDPAddr("udp", r.target)
			f, err = net.DialUDP("udp", nil, ta)
			if err != nil {
				r.mu.Unlock()
				continue
			}
			r.flows[from.String()] = f
			go func(f *net.UDPConn, back *net.UDPAddr) {
				b := make([]byte, 64<<10)
				for {
					n, err := f.Read(b)
					if err != nil {
						return
					}
					if !r.dropUDP() {
						_, _ = r.udp.WriteToUDP(b[:n], back)
					}
				}
			}(f, from)
		}
		r.mu.Unlock()
		_, _ = f.Write(buf[:n])
	}
}

type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, strings.TrimSpace(fmt.Sprintf(format, args...)))
}

func (l *logLines) count(sub string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, s := range l.lines {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

func (l *logLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

type resumeRig struct {
	d      *fakeDaemon
	srv    *trpserver.Server
	relay  *relay
	signer ssh.Signer
	slog   *logLines
	ctx    context.Context
}

func newResumeRig(t *testing.T, hold time.Duration) *resumeRig {
	t.Helper()
	return newKeyRig(t, hold, "")
}

func newKeyRig(t *testing.T, hold time.Duration, options string) *resumeRig {
	t.Helper()
	d := startFakeDaemon(t)
	s := newSigner(t)
	keys := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(keys, []byte(keyLine(options, s)), 0o600); err != nil {
		t.Fatal(err)
	}
	slog := &logLines{}
	srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: d.sock, Logf: slog.logf, Hold: hold})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()
	return &resumeRig{d: d, srv: srv, relay: newRelay(t, srv.Addr().String()), signer: s, slog: slog, ctx: ctx}
}

func (r *resumeRig) dial(t *testing.T, o trpclient.Options) *trpclient.Client {
	t.Helper()
	o.Addr, o.Pin, o.Signers = r.relay.addr(), r.srv.Pin(), []ssh.Signer{r.signer}
	dctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	defer cancel()
	c, err := trpclient.Dial(dctx, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func (r *resumeRig) openEcho(t *testing.T, c *trpclient.Client) net.Conn {
	t.Helper()
	lc, err := c.OpenLink(r.ctx, federation.StreamOpen{From: "hub"})
	if err != nil {
		t.Fatal(err)
	}
	echo(t, lc)
	select {
	case <-r.d.peers:
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon saw no link connection")
	}
	return lc
}

func pump(t *testing.T, c net.Conn, n int, mid func()) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(60 * time.Second))
	block := func(i int) []byte { return bytes.Repeat([]byte{byte(i), byte(i >> 8), 0x5a}, 300) }
	errc := make(chan error, 1)
	go func() {
		for i := range n {
			if _, err := c.Write(block(i)); err != nil {
				errc <- err
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		errc <- nil
	}()
	got := make([]byte, len(block(0)))
	for i := range n {
		if i == n/2 && mid != nil {
			mid()
		}
		if _, err := io.ReadFull(c, got); err != nil {
			t.Fatalf("ASSERTION: block %d of %d did not come back: %v", i, n, err)
		}
		if !bytes.Equal(got, block(i)) {
			t.Fatalf("ASSERTION: block %d came back changed: the stream lost or repeated bytes", i)
		}
	}
	if err := <-errc; err != nil {
		t.Fatalf("a write failed: %v", err)
	}
}

func (r *resumeRig) noNewDaemonConn(t *testing.T) {
	t.Helper()
	select {
	case p := <-r.d.peers:
		t.Fatalf("ASSERTION: the daemon saw a second link connection %+v: the stream was opened again, not resumed", p)
	default:
	}
}

// TestLinkStreamOutlivesAnOutage takes the network away for two seconds in
// the middle of a stream of echoed blocks, as a laptop that sleeps or
// changes Wi-Fi does, and checks the stream goes on with every byte once
// the network is back.
//
// How it could pass wrongly, and what holds each case:
//   - The client could open a fresh stream after the outage: the fake daemon
//     counts link connections and must see one only.
//   - The outage could miss the connection: the server must log a resumed
//     session, which needs a new connection.
//   - Bytes could be lost or sent twice at the resume: every block is
//     numbered and checked in order.
func TestLinkStreamOutlivesAnOutage(t *testing.T) {
	r := newResumeRig(t, 0)
	c := r.dial(t, trpclient.Options{LinkResume: true})
	lc := r.openEcho(t, c)
	pump(t, lc, 400, func() {
		r.relay.outage.Store(true)
		r.relay.cut()
		c.Reconnect()
		time.Sleep(2 * time.Second)
		r.relay.outage.Store(false)
	})
	r.noNewDaemonConn(t)
	if r.slog.count("resumed session") == 0 {
		t.Fatalf("ASSERTION: the server logged no resumed session:\n%s", r.slog)
	}
	if r.slog.count("connection from") == 0 {
		t.Fatalf("ASSERTION: the server did not log why the old connection ended:\n%s", r.slog)
	}
}

// TestLinkMovesFromTCPToQUIC starts with UDP blocked, so the link comes up
// over TCP, then lets UDP through, and checks the session moves to QUIC by
// itself while a stream on it goes on.
//
// How it could pass wrongly: the first connection could already be QUIC,
// so the test checks it is TCP before it lets UDP through. The move could
// be a new session with a new stream: the daemon must see one link
// connection only.
func TestLinkMovesFromTCPToQUIC(t *testing.T) {
	t.Run("link", func(t *testing.T) {
		linkMovesToQUIC(t, trpclient.Options{LinkResume: true, PreferQUIC: true})
	})
	t.Run("link later", func(t *testing.T) { linkMovesToQUIC(t, trpclient.Options{MayLink: true}) })
}

func linkMovesToQUIC(t *testing.T, o trpclient.Options) {
	r := newResumeRig(t, 0)
	r.relay.blockUDP.Store(true)
	o.UpgradeAfter = 200 * time.Millisecond
	c := r.dial(t, o)
	c.BecomeLink()
	if k := c.Kind(); k != "tcp" {
		t.Fatalf("the first connection is %s, want tcp while UDP is blocked", k)
	}
	lc := r.openEcho(t, c)
	pump(t, lc, 300, func() {
		r.relay.blockUDP.Store(false)
		deadline := time.Now().Add(20 * time.Second)
		for c.Kind() != "quic" {
			if time.Now().After(deadline) {
				t.Fatalf("ASSERTION: the link stayed on %s after UDP came back", c.Kind())
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	r.noNewDaemonConn(t)
	if c.Moves() == 0 {
		t.Fatal("ASSERTION: the client counted no move of the session")
	}
}

// TestASilentTCPLinkMovesToANewConnection stops the bytes of the TCP connection
// and lets new connections through, as a router that forgot the connection does.
// Nothing tells the client. It must move the session to a new connection within
// seconds, with no loss of the session, and the stream must go on.
func TestASilentTCPLinkMovesToANewConnection(t *testing.T) {
	r := newResumeRig(t, 0)
	r.relay.blockUDP.Store(true)
	lines := &logLines{}
	c := r.dial(t, trpclient.Options{LinkResume: true, Logf: lines.logf})
	if k := c.Kind(); k != "tcp" {
		t.Fatalf("the connection is %s, want tcp", k)
	}
	lc := r.openEcho(t, c)
	r.relay.frozen.Store(r.relay.made.Load())
	froze := time.Now()
	pump(t, lc, 3, nil)
	if took := time.Since(froze); took > 8*time.Second {
		t.Errorf("ASSERTION: the stream stood still for %s, want at most 8s", took)
	}
	r.noNewDaemonConn(t)
	if c.Moves() != 1 || lines.count("lost the connection") != 0 {
		t.Fatalf("ASSERTION: %d moves, want one and no lost connection:\n%s", c.Moves(), lines)
	}
}

// TestLinkGivesUpWhenTheSessionIsGone holds the network away longer than the
// server keeps the session, and checks the client gives up with
// ErrSessionLost, so the host link dials again from the start instead of
// waiting on streams that no longer exist.
func TestLinkGivesUpWhenTheSessionIsGone(t *testing.T) {
	r := newResumeRig(t, 300*time.Millisecond)
	r.relay.blockUDP.Store(true)
	c := r.dial(t, trpclient.Options{LinkResume: true})
	if k := c.Kind(); k != "tcp" {
		t.Fatalf("the connection is %s, want tcp, so the cut ends it on the server at once", k)
	}
	lc := r.openEcho(t, c)
	r.relay.outage.Store(true)
	r.relay.cut()
	c.Reconnect()
	time.Sleep(2 * time.Second)
	r.relay.outage.Store(false)
	_ = lc.SetReadDeadline(time.Now().Add(30 * time.Second))
	_, err := lc.Read(make([]byte, 1))
	if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("ASSERTION: the stream read %v, want the end of the session", err)
	}
	if !errors.Is(err, trpclient.ErrSessionLost) {
		t.Fatalf("ASSERTION: the stream ended with %v, want ErrSessionLost", err)
	}
}
