package transport

import (
	"context"
	"io"
	"testing"
	"time"

	"tuios.dev/trp/internal/linkshim"
)

// TestE2EOutageRecoveryDoesNotWaitForTheQUICBackoff writes during an 8 s
// outage and times the echo after the link comes back. QUIC alone sends its
// next probe about 5 s after the end of this outage. The stall probe finds
// the path in well under a second.
func TestE2EOutageRecoveryDoesNotWaitForTheQUICBackoff(t *testing.T) {
	if testing.Short() {
		t.Skip("an 8 s outage")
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
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1)
	for range 5 {
		if _, err := st.Write([]byte("a")); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(st, buf); err != nil {
			t.Fatal(err)
		}
	}

	shim.Outage(true)
	time.Sleep(500 * time.Millisecond)
	if _, err := st.Write([]byte("b")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(7500 * time.Millisecond)
	shim.Outage(false)
	back := time.Now()
	_ = st.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.ReadFull(st, buf); err != nil {
		t.Fatal(err)
	}
	took := time.Since(back)
	t.Logf("echo %.0f ms after the outage", float64(took.Microseconds())/1000)
	if buf[0] != 'b' {
		t.Fatalf("echo %q, want b", buf)
	}
	if took > time.Second {
		t.Fatalf("the echo came %v after the outage, want under 1 s", took)
	}
}

// TestE2ESilenceTellsThatThePeerStoppedAnswering writes during an outage. The
// connection must tell after SilentAfter, long before it ends, and must not tell
// while the peer answers.
func TestE2ESilenceTellsThatThePeerStoppedAnswering(t *testing.T) {
	if testing.Short() {
		t.Skip("a 3 s outage")
	}
	s := startEcho(t, ListenOptions{NoTCP: true})
	shim, err := linkshim.New(s.l.Addr().String(), linkshim.Profile{}, linkshim.Profile{}, 1)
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
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(st, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	silence := c.(Silent).Silence()
	select {
	case <-silence:
		t.Fatal("an answered write counts as silence")
	case <-time.After(SilentAfter + time.Second):
	}
	shim.Outage(true)
	start := time.Now()
	if _, err := st.Write([]byte("b")); err != nil {
		t.Fatal(err)
	}
	keys := time.NewTicker(25 * time.Millisecond)
	defer keys.Stop()
	end := time.After(SilentAfter + time.Second)
	for {
		select {
		case <-keys.C:
			if _, err := st.Write([]byte("c")); err != nil {
				t.Fatal(err)
			}
		case <-silence:
			if took := time.Since(start); took < SilentAfter {
				t.Fatalf("told after %s, want %s of silence first", took, SilentAfter)
			}
			return
		case <-end:
			t.Fatal("continued input postponed the warning")
		}
	}
}

// TestStallProbeIsQuietOnAnAnsweredWrite checks that a write the peer
// answered sends no probe, so an idle connection stays quiet.
func TestStallProbeIsQuietOnAnAnsweredWrite(t *testing.T) {
	s := startEcho(t, ListenOptions{NoTCP: true})
	prof := linkshim.Profile{Delay: 25 * time.Millisecond}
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
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	q := c.(*quicConn)
	buf := make([]byte, 2)
	for range 5 {
		for _, b := range []string{"a", "b"} {
			if _, err := st.Write([]byte(b)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := io.ReadFull(st, buf); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		before := q.c.ConnectionStats().PacketsSent
		time.Sleep(time.Second)
		if sent := q.c.ConnectionStats().PacketsSent - before; sent > 1 {
			t.Fatalf("%d packets went out in 1 s after an answered write, want at most 1", sent)
		}
	}
	if q.probe.armed.Load() {
		t.Fatal("the probe is still armed on an idle connection")
	}
}

// TestStallProbeIsNotReadAsADatagram checks that the empty datagram of a
// probe never reaches the application.
func TestStallProbeIsNotReadAsADatagram(t *testing.T) {
	s := startEcho(t, ListenOptions{NoTCP: true})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := dialer(s, true, false).Dial(ctx, s.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseWithError(0, "")
	q := c.(*quicConn)
	if err := q.c.SendDatagram(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.SendDatagram([]byte("x")); err != nil {
		t.Fatal(err)
	}
	b, err := c.ReceiveDatagram(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "x" {
		t.Fatalf("got datagram %q, want x", b)
	}
}
