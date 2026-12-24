package linkresume

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"testing"
	"time"
)

func attachPair(t *testing.T, a, b *Conn) (net.Conn, net.Conn) {
	t.Helper()
	pa, pb := net.Pipe()
	attachOver(t, a, b, pa, pb)
	return pa, pb
}

func attachOver(t *testing.T, a, b *Conn, pa, pb net.Conn) {
	t.Helper()
	ra, rb := a.Received(), b.Received()
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := a.Attach(pa, rb); err != nil {
			t.Errorf("attach a: %v", err)
		}
	})
	wg.Go(func() {
		if err := b.Attach(pb, ra); err != nil {
			t.Errorf("attach b: %v", err)
		}
	})
	wg.Wait()
}

type breaksMidWrite struct {
	net.Conn
	left int
}

func (c *breaksMidWrite) Write(p []byte) (int, error) {
	if len(p) < c.left {
		c.left -= len(p)
		return c.Conn.Write(p)
	}
	n, _ := c.Conn.Write(p[:c.left])
	c.left = 0
	_ = c.Close()
	return n, io.ErrClosedPipe
}

func payload(n int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed+1))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// TestStreamGoesOnAcrossCarrierLoss sends 3 MB each way while the carrier
// breaks again and again, and checks that each side reads exactly what the
// other wrote, in order, with no gap and no repeat. A carrier breaks after
// 512 KB one way, not after a time, so a fast machine sees the cuts too. That
// is twice the window, so each attach ends before its carrier breaks.
//
// How it could pass wrongly: a resume that sends nothing again would lose
// bytes, and one that sends too much would repeat them. Both show up as a
// byte mismatch, because the payload is random and is compared whole.
func TestStreamGoesOnAcrossCarrierLoss(t *testing.T) {
	a, b := New(Options{Window: 256 << 10}), New(Options{Window: 256 << 10})
	defer a.Close()
	defer b.Close()
	attach := func() {
		pa, pb := net.Pipe()
		attachOver(t, a, b, &breaksMidWrite{Conn: pa, left: 512 << 10}, &breaksMidWrite{Conn: pb, left: 512 << 10})
	}
	attach()

	const size = 3 << 20
	ab, ba := payload(size, 1), payload(size, 2)
	var wg sync.WaitGroup
	var gotB, gotA []byte
	var errB, errA error
	wg.Go(func() { _, _ = a.Write(ab); _ = a.CloseWrite() })
	wg.Go(func() { _, _ = b.Write(ba); _ = b.CloseWrite() })
	wg.Go(func() { gotB, errB = io.ReadAll(b) })
	wg.Go(func() { gotA, errA = io.ReadAll(a) })

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	cuts := 0
	timeout := time.After(30 * time.Second)
	for running := true; running; {
		select {
		case <-done:
			running = false
		case <-timeout:
			t.Fatal("the transfer did not finish")
		case <-time.After(time.Millisecond):
			if !a.Attached() && !b.Attached() {
				attach()
				cuts++
			}
		}
	}
	if errA != nil || errB != nil {
		t.Fatalf("read errors: %v %v", errA, errB)
	}
	if !bytes.Equal(gotB, ab) || !bytes.Equal(gotA, ba) {
		t.Fatalf("ASSERTION: bytes differ after %d cuts: got %d and %d bytes of %d", cuts, len(gotB), len(gotA), size)
	}
	if cuts < 5 {
		t.Fatalf("ASSERTION: the carrier was cut %d times, want at least 5", cuts)
	}
}

// TestEndOfWritesSurvivesALoss cuts the carrier right after CloseWrite, before
// the peer read the end, and checks the peer still reads every byte and then
// io.EOF after the resume.
func TestEndOfWritesSurvivesALoss(t *testing.T) {
	a, b := New(Options{}), New(Options{})
	defer a.Close()
	defer b.Close()
	pa, pb := net.Pipe()
	_ = pb.Close()
	_ = a.Attach(pa, 0)
	for a.Attached() {
		time.Sleep(time.Millisecond)
	}
	msg := []byte("the run ended with code 0")
	if _, err := a.Write(msg); err != nil {
		t.Fatal(err)
	}
	_ = a.CloseWrite()
	attachPair(t, a, b)
	_ = b.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, err := io.ReadAll(b)
	if err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("ASSERTION: read %q, %v after the resume, want %q and io.EOF", got, err, msg)
	}
}

// TestCloseDeliversTheLastBytes closes one end right after a write and checks
// the peer reads the write before io.EOF.
func TestCloseDeliversTheLastBytes(t *testing.T) {
	a, b := New(Options{}), New(Options{})
	defer b.Close()
	attachPair(t, a, b)
	if _, err := a.Write([]byte("bye")); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	_ = b.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, err := io.ReadAll(b)
	if err != nil || string(got) != "bye" {
		t.Fatalf("ASSERTION: read %q, %v, want bye and io.EOF", got, err)
	}
	select {
	case <-a.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("ASSERTION: the closed end did not finish after the peer acknowledged")
	}
}

// TestParkGivesUp checks a stream with no carrier ends with ErrGone after
// its park time, so a dead peer does not hold a daemon connection forever.
func TestParkGivesUp(t *testing.T) {
	a, b := New(Options{Park: 100 * time.Millisecond}), New(Options{})
	defer b.Close()
	pa, _ := attachPair(t, a, b)
	_ = pa.Close()
	_ = a.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := a.Read(make([]byte, 1)); !errors.Is(err, ErrGone) {
		t.Fatalf("ASSERTION: read returned %v, want ErrGone", err)
	}
}

// TestPeerAheadIsRefused checks that a peer that claims bytes this side
// never sent ends the stream instead of corrupting it.
func TestPeerAheadIsRefused(t *testing.T) {
	a := New(Options{})
	pa, _ := net.Pipe()
	if err := a.Attach(pa, 10); !errors.Is(err, ErrDesync) {
		t.Fatalf("ASSERTION: attach returned %v, want ErrDesync", err)
	}
}

// TestNoWakeupsWhenIdle checks that an idle attached stream starts no timer:
// the ack timer runs only after data came in.
func TestNoWakeupsWhenIdle(t *testing.T) {
	a, b := New(Options{}), New(Options{})
	defer a.Close()
	defer b.Close()
	attachPair(t, a, b)
	a.mu.Lock()
	armed := a.ackTimer != nil
	a.mu.Unlock()
	if armed {
		t.Fatal("ASSERTION: an idle stream armed its ack timer")
	}
}
