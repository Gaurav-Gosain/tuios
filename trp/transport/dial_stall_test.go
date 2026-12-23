package transport

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"tuios.dev/trp/internal/linkshim"
)

func earlyDial(t *testing.T, rtt time.Duration, outage func(*linkshim.Shim)) (*Dialer, *linkshim.Shim, Conn) {
	t.Helper()
	s := startEcho(t, ListenOptions{})
	prof := linkshim.Profile{Delay: rtt / 2}
	shim, err := linkshim.New(s.l.Addr().String(), prof, prof, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shim.Close() })
	d := &Dialer{Pin: s.id.Pin(), Failures: NewFailureCache("")}
	only := &Dialer{Pin: s.id.Pin(), NoTCP: true}
	only.tlsConfig()
	d.tlsConfig()
	d.session = only.session
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	first, err := only.Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	echo(t, first, 10)
	_ = first.CloseWithError(0, "")
	outage(shim)
	c, err := d.Dial(ctx, shim.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	if c.Kind() != KindQUIC {
		t.Fatalf("setup: the second dial gave %v, want an early QUIC connection", c.Kind())
	}
	return d, shim, c
}

// TestALostPacketOnASlowLinkDoesNotEndQUIC: on a link with a round trip of
// 300 ms, one lost packet made a fast reconnect fail after 859 ms and turned
// QUIC off for a day.
func TestALostPacketOnASlowLinkDoesNotEndQUIC(t *testing.T) {
	d, shim, c := earlyDial(t, 300*time.Millisecond, func(s *linkshim.Shim) {
		s.BlockUDP(true)
		time.AfterFunc(500*time.Millisecond, func() { s.BlockUDP(false) })
	})
	select {
	case <-c.HandshakeComplete():
	case <-c.Context().Done():
		t.Fatalf("ASSERTION: the connection ended: %v", Cause(c))
	case <-time.After(10 * time.Second):
		t.Fatal("ASSERTION: the handshake never finished")
	}
	echo(t, c, 10)
	time.Sleep(2 * time.Second)
	if err := Cause(c); err != nil {
		t.Errorf("ASSERTION: the connection ended later: %v", err)
	}
	if d.Failures.Failed(shim.Addr()) {
		t.Error("ASSERTION: a link that lost packets is remembered as one with no QUIC")
	}
}

// TestAShortBreakOnAFastLinkDoesNotEndQUIC: on a link with a round trip of
// 10 ms, the dial gave up on QUIC before QUIC sent its first packet again.
func TestAShortBreakOnAFastLinkDoesNotEndQUIC(t *testing.T) {
	for _, outage := range []time.Duration{280 * time.Millisecond, 500 * time.Millisecond} {
		d, shim, c := earlyDial(t, 10*time.Millisecond, func(s *linkshim.Shim) {
			s.BlockUDP(true)
			time.AfterFunc(outage, func() { s.BlockUDP(false) })
		})
		select {
		case <-c.HandshakeComplete():
			echo(t, c, 10)
		case <-c.Context().Done():
			t.Errorf("ASSERTION: a break of %v ended the connection: %v", outage, Cause(c))
		case <-time.After(10 * time.Second):
			t.Errorf("ASSERTION: after a break of %v the handshake never finished", outage)
		}
		if d.Failures.Failed(shim.Addr()) {
			t.Errorf("ASSERTION: a link with a break of %v is remembered as one with no QUIC", outage)
		}
	}
}

// TestAStallIsFoundWithinTheRoundTripsOfTheLink: when UDP is blocked, an
// early connection ends soon, and the next dial goes to TCP.
func TestAStallIsFoundWithinTheRoundTripsOfTheLink(t *testing.T) {
	for rtt, limit := range map[time.Duration]time.Duration{4 * time.Millisecond: 2 * time.Second, 100 * time.Millisecond: 2 * time.Second} {
		start := time.Time{}
		d, shim, c := earlyDial(t, rtt, func(s *linkshim.Shim) { s.BlockUDP(true); start = time.Now() })
		<-c.Context().Done()
		var ce *CloseError
		if err := Cause(c); !errors.As(err, &ce) || ce.Code != CodeQUICStalled {
			t.Fatalf("ASSERTION: the stalled connection ended with %v", err)
		}
		if took := time.Since(start); took > limit {
			t.Errorf("ASSERTION: with a round trip of %v the stall was found after %v, want at most %v", rtt, took, limit)
		}
		next, err := d.Dial(t.Context(), shim.Addr())
		if err != nil {
			t.Fatal(err)
		}
		if next.Kind() != KindTCP {
			t.Errorf("ASSERTION: the next dial gave %v, want tcp", next.Kind())
		}
		_ = next.CloseWithError(0, "")
	}
}

// TestOneFailureOfQUICIsForgottenSoon: one failure turned QUIC off for a day.
// The time now grows with each failure in a row, up to a day, also in a new
// process.
func TestOneFailureOfQUICIsForgottenSoon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quic-failures")
	at := time.Now()
	open := func() *FailureCache {
		c := NewFailureCache(path)
		c.now = func() time.Time { return at }
		return c
	}
	for i, want := range []time.Duration{time.Minute, 8 * time.Minute, 64 * time.Minute, 512 * time.Minute, QUICFailureTTL, QUICFailureTTL} {
		c := open()
		c.Record("host:1")
		c.Record("host:1")
		c = open()
		at = at.Add(want - 2*time.Second)
		if !c.Failed("host:1") {
			t.Errorf("ASSERTION: failure %d in a row is forgotten before %v", i+1, want)
		}
		at = at.Add(3 * time.Second)
		if c.Failed("host:1") {
			t.Errorf("ASSERTION: failure %d in a row is remembered after %v", i+1, want)
		}
	}
	c := open()
	c.Clear("host:1")
	c.Record("host:1")
	at = at.Add(2 * time.Minute)
	if open().Failed("host:1") {
		t.Error("ASSERTION: a success does not start the count again")
	}
}
