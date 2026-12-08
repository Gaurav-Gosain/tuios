package transport

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/internal/linkshim"
)

type server struct {
	l     *Listener
	id    *Identity
	conns chan Conn
	used0 sync.Map
}

func startEcho(t *testing.T, opts ListenOptions) *server {
	t.Helper()
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen("127.0.0.1:0", id, opts)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{l: l, id: id, conns: make(chan Conn, 16)}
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
			select {
			case s.conns <- c:
			default:
			}
			go func() {
				<-c.HandshakeComplete()
				s.used0.Store(c, c.Used0RTT())
			}()
			go func() {
				for {
					b, err := c.ReceiveDatagram(c.Context())
					if err != nil {
						return
					}
					_ = c.SendDatagram(b)
				}
			}()
			go func() {
				for {
					st, err := c.AcceptStream(c.Context())
					if err != nil {
						return
					}
					go func() {
						_, _ = io.Copy(st, st)
						_ = st.CloseWrite()
					}()
				}
			}()
		}
	}()
	return s
}

func dialer(s *server, quic, tcp bool) *Dialer {
	return &Dialer{Pin: s.id.Pin(), NoQUIC: !quic, NoTCP: !tcp}
}

func carriers() []struct {
	name      string
	quic, tcp bool
	kind      Kind
} {
	return []struct {
		name      string
		quic, tcp bool
		kind      Kind
	}{
		{"quic", true, false, KindQUIC},
		{"tcp", false, true, KindTCP},
	}
}

func echo(t *testing.T, c Conn, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]byte, n)
	_, _ = rand.Read(want)
	go func() {
		_, _ = st.Write(want)
		_ = st.CloseWrite()
	}()
	_ = st.SetReadDeadline(time.Now().Add(30 * time.Second))
	got, err := io.ReadAll(st)
	if err != nil {
		t.Fatalf("read echo: %v (got %d of %d bytes)", err, len(got), n)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("echo differs: got %d bytes, want %d", len(got), n)
	}
	_ = st.Close()
}

func TestE2EEchoOnEachCarrierThroughABadLink(t *testing.T) {
	for _, cr := range carriers() {
		t.Run(cr.name, func(t *testing.T) {
			s := startEcho(t, ListenOptions{})
			prof := linkshim.Profile{Delay: 25 * time.Millisecond, Loss: 0.02, Rate: 50e6}
			shim, err := linkshim.New(s.l.Addr().String(), prof, prof, 1)
			if err != nil {
				t.Fatal(err)
			}
			defer shim.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			c, err := dialer(s, cr.quic, cr.tcp).Dial(ctx, shim.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseWithError(0, "")
			if c.Kind() != cr.kind {
				t.Fatalf("kind = %v, want %v", c.Kind(), cr.kind)
			}
			echo(t, c, 1<<20)
			got := false
			for i := 0; i < 50 && !got; i++ {
				if err := c.SendDatagram([]byte("ping")); err != nil {
					t.Fatal(err)
				}
				dctx, dcancel := context.WithTimeout(ctx, 200*time.Millisecond)
				b, err := c.ReceiveDatagram(dctx)
				dcancel()
				got = err == nil && string(b) == "ping"
			}
			if !got {
				t.Fatal("no datagram came back")
			}
			if c.NativeDatagrams() != (cr.kind == KindQUIC) {
				t.Fatalf("NativeDatagrams = %v on %v", c.NativeDatagrams(), cr.kind)
			}
			if cr.kind == KindQUIC && shim.Stats.UpDrops.Load()+shim.Stats.DownDrops.Load() == 0 {
				t.Fatal("the link dropped nothing, so the test did not test loss")
			}
		})
	}
}

func TestE2EWrongPinIsRefused(t *testing.T) {
	for _, cr := range carriers() {
		t.Run(cr.name, func(t *testing.T) {
			s := startEcho(t, ListenOptions{})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c, err := dialer(s, cr.quic, cr.tcp).Dial(ctx, s.l.Addr().String())
			if err != nil {
				t.Fatalf("right pin: %v", err)
			}
			echo(t, c, 10)
			_ = c.CloseWithError(0, "")

			other, err := GenerateIdentity()
			if err != nil {
				t.Fatal(err)
			}
			d := &Dialer{Pin: other.Pin(), NoQUIC: !cr.quic, NoTCP: !cr.tcp}
			c, err = d.Dial(ctx, s.l.Addr().String())
			if err == nil {
				_ = c.CloseWithError(0, "")
				t.Fatal("a wrong pin connected")
			}
			if !errors.Is(err, ErrPinMismatch) && !bytes.Contains([]byte(err.Error()), []byte("pin")) {
				t.Fatalf("wrong pin failed with %v, want a pin error", err)
			}
		})
	}
}

func TestE2EFallbackToTCPWhenUDPIsBlocked(t *testing.T) {
	s := startEcho(t, ListenOptions{})
	shim, err := linkshim.New(s.l.Addr().String(), linkshim.Profile{}, linkshim.Profile{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer shim.Close()
	cachePath := filepath.Join(t.TempDir(), "quic-failures")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	d := &Dialer{Pin: s.id.Pin(), Failures: NewFailureCache(cachePath)}
	c, err := d.Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	if c.Kind() != KindQUIC {
		t.Fatalf("with UDP open the winner is %v, want quic", c.Kind())
	}
	_ = c.CloseWithError(0, "")
	if d.Failures.Failed(shim.Addr()) {
		t.Fatal("QUIC worked but was recorded as failed")
	}

	shim.BlockUDP(true)
	d = &Dialer{Pin: s.id.Pin(), Failures: NewFailureCache(cachePath)}
	start := time.Now()
	c, err = d.Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	if c.Kind() != KindTCP {
		t.Fatalf("with UDP blocked the winner is %v, want tcp", c.Kind())
	}
	if took < RaceDelay {
		t.Fatalf("TCP won after %v, before the %v race delay", took, RaceDelay)
	}
	echo(t, c, 4096)
	_ = c.CloseWithError(0, "")

	deadline := time.Now().Add(10 * time.Second)
	for !d.Failures.Failed(shim.Addr()) {
		if time.Now().After(deadline) {
			t.Fatal("the QUIC failure was never recorded")
		}
		time.Sleep(50 * time.Millisecond)
	}
	d = &Dialer{Pin: s.id.Pin(), Failures: NewFailureCache(cachePath)}
	start = time.Now()
	c, err = d.Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	took = time.Since(start)
	_ = c.CloseWithError(0, "")
	if c.Kind() != KindTCP || took >= RaceDelay {
		t.Fatalf("after a recorded failure: %v in %v, want tcp at once", c.Kind(), took)
	}
}

func TestE2EServerDownRecordsNoQUICFailure(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	d := &Dialer{Pin: id.Pin(), Failures: NewFailureCache("")}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if c, err := d.Dial(ctx, addr); err == nil {
		_ = c.CloseWithError(0, "")
		t.Fatal("dial to a closed port worked")
	}
	if d.Failures.Failed(addr) {
		t.Fatal("a server that is down turned QUIC off for the host")
	}
}

// A reader that stops reading one stream must not stop another stream.
func TestE2EStalledStreamDoesNotBlockOthers(t *testing.T) {
	for _, cr := range carriers() {
		t.Run(cr.name, func(t *testing.T) {
			id, err := GenerateIdentity()
			if err != nil {
				t.Fatal(err)
			}
			l, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: !cr.quic, NoTCP: !cr.tcp})
			if err != nil {
				t.Fatal(err)
			}
			defer l.Shutdown()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			srv := make(chan Conn, 1)
			go func() {
				c, err := l.Accept(ctx)
				if err == nil {
					srv <- c
				}
			}()
			c, err := (&Dialer{Pin: id.Pin(), NoQUIC: !cr.quic, NoTCP: !cr.tcp}).Dial(ctx, l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseWithError(0, "")
			stalled, err := c.OpenStream(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var written atomic.Int64
			go func() {
				chunk := make([]byte, 32<<10)
				for {
					n, err := stalled.Write(chunk)
					written.Add(int64(n))
					if err != nil {
						return
					}
				}
			}()
			sc := <-srv
			first, err := sc.AcceptStream(ctx)
			if err != nil {
				t.Fatal(err)
			}
			_ = first
			var last int64 = -1
			for i := 0; ; i++ {
				time.Sleep(100 * time.Millisecond)
				now := written.Load()
				if now == last && now > 0 {
					break
				}
				if i > 100 {
					t.Fatal("the stalled writer never stopped")
				}
				last = now
			}
			if last > 64<<20 {
				t.Fatalf("the stalled stream took %d bytes; flow control did not hold it", last)
			}
			go func() {
				for {
					st, err := sc.AcceptStream(ctx)
					if err != nil {
						return
					}
					go func() { _, _ = io.Copy(st, st); _ = st.CloseWrite() }()
				}
			}()
			start := time.Now()
			echo(t, c, 64<<10)
			if took := time.Since(start); took > 2*time.Second {
				t.Fatalf("a second stream took %v next to a stalled one", took)
			}
		})
	}
}

func TestE2ECloseErrorReachesPeer(t *testing.T) {
	for _, cr := range carriers() {
		t.Run(cr.name, func(t *testing.T) {
			s := startEcho(t, ListenOptions{})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c, err := dialer(s, cr.quic, cr.tcp).Dial(ctx, s.l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			echo(t, c, 10)
			sc := <-s.conns
			_ = sc.CloseWithError(7, "server going away")
			_, err = c.AcceptStream(ctx)
			var ce *CloseError
			if !errors.As(err, &ce) {
				t.Fatalf("peer saw %v, want a CloseError", err)
			}
			if ce.Code != 7 || ce.Reason != "server going away" || !ce.Remote {
				t.Fatalf("peer saw %+v", ce)
			}
		})
	}
}

func TestE2EZeroRTTOnSecondQUICDial(t *testing.T) {
	s := startEcho(t, ListenOptions{NoTCP: true})
	d := dialer(s, true, false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	used := func() bool {
		t.Helper()
		c, err := d.Dial(ctx, s.l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		echo(t, c, 10)
		<-c.HandshakeComplete()
		sc := <-s.conns
		<-sc.HandshakeComplete()
		v := sc.Used0RTT()
		_ = c.CloseWithError(0, "")
		return v
	}
	if used() {
		t.Fatal("the first dial used 0-RTT with no ticket")
	}
	if !used() {
		t.Fatal("the second dial did not use 0-RTT")
	}
}

func TestE2EMigrationKeepsTheConnection(t *testing.T) {
	s := startEcho(t, ListenOptions{NoTCP: true})
	prof := linkshim.Profile{Delay: 10 * time.Millisecond}
	shim, err := linkshim.New(s.l.Addr().String(), prof, prof, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer shim.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := dialer(s, true, false).Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseWithError(0, "")
	echo(t, c, 32<<10)
	sc := <-s.conns
	before := sc.RemoteAddr().String()
	local := c.LocalAddr().String()

	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write([]byte("before ")); err != nil {
		t.Fatal(err)
	}
	if err := c.(Migrator).Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := st.Write([]byte("after")); err != nil {
		t.Fatal(err)
	}
	_ = st.CloseWrite()
	_ = st.SetReadDeadline(time.Now().Add(10 * time.Second))
	got, err := io.ReadAll(st)
	if err != nil || string(got) != "before after" {
		t.Fatalf("stream across the move: %q, %v", got, err)
	}
	echo(t, c, 32<<10)
	after := sc.RemoteAddr().String()
	if after == before {
		t.Fatalf("the server still sees %s; the path did not move", before)
	}
	if c.LocalAddr().String() == local {
		t.Fatal("the client's local address did not change")
	}
}

// TestE2EWriteInAnOutageArrivesSoonAfter cuts the link for 8 s and writes
// 2 s into the cut. QUIC backs off its probe timeout, so on its own the next
// probe after the cut can come seconds late. The nudge must get the write
// through soon after the link comes back.
func TestE2EWriteInAnOutageArrivesSoonAfter(t *testing.T) {
	if os.Getenv("TRP_NUDGE_OFF") == "1" {
		nudgeOff.Store(true)
		defer nudgeOff.Store(false)
	}
	s := startEcho(t, ListenOptions{NoTCP: true})
	prof := linkshim.Profile{Delay: 25 * time.Millisecond}
	shim, err := linkshim.New(s.l.Addr().String(), prof, prof, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer shim.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := dialer(s, true, false).Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseWithError(0, "")
	echo(t, c, 32<<10)
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1)
	for _, b := range []byte("ab") {
		if _, err := st.Write([]byte{b}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(st, buf); err != nil || buf[0] != b {
			t.Fatalf("echo before the cut: %q, %v", buf, err)
		}
	}
	shim.Outage(true)
	time.Sleep(2 * time.Second)
	if _, err := st.Write([]byte("c")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(6 * time.Second)
	shim.Outage(false)
	back := time.Now()
	_ = st.SetReadDeadline(back.Add(20 * time.Second))
	if _, err := io.ReadFull(st, buf); err != nil || buf[0] != 'c' {
		t.Fatalf("echo after the cut: %q, %v", buf, err)
	}
	took := time.Since(back)
	t.Logf("the echo came %v after the link came back", took)
	if took > time.Second {
		t.Fatalf("the echo came %v after the link came back, want under 1 s", took)
	}
}
