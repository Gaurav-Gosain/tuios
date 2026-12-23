package transport

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// Bytes that wait unread in a stream when the peer resets it go back to the
// connection window. Before, 16 MiB of such bytes stalled every stream on
// the TCP carrier.
func TestE2EResetStreamReturnsItsWindow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	go func() {
		c, err := ln.Accept(ctx)
		if err != nil {
			return
		}
		Admit(c)
		for {
			if _, err := c.AcceptStream(ctx); err != nil {
				return
			}
		}
	}()
	d := &Dialer{Pin: id.Pin(), NoQUIC: true}
	c, err := d.Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	junk := make([]byte, 1<<20)
	for i := range 20 {
		s, err := c.OpenStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_ = s.SetWriteDeadline(time.Now().Add(3 * time.Second))
		if _, err := s.Write(junk); err != nil {
			if os.IsTimeout(err) {
				t.Fatalf("stream %d: the write stalled after %d MiB of reset streams", i+1, i)
			}
			t.Fatal(err)
		}
		s.Abort(0)
		time.Sleep(50 * time.Millisecond)
	}
}

// Before Admit, a server takes one peer stream. Data on any other stream is
// dropped at once and not buffered.
func TestE2EServerTakesOneStreamBeforeAdmit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	accepted := make(chan Stream, 8)
	go func() {
		c, err := ln.Accept(ctx)
		if err != nil {
			return
		}
		for {
			s, err := c.AcceptStream(ctx)
			if err != nil {
				return
			}
			accepted <- s
		}
	}()
	c, err := (&Dialer{Pin: id.Pin(), NoQUIC: true}).Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	for range 3 {
		s, err := c.OpenStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = s.Write([]byte("x"))
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(accepted); n != 1 {
		t.Fatalf("the server took %d streams before Admit, want 1", n)
	}
}

// An address that has all its places gets no more until one of them is past its
// four seconds, and a dial that waits for that gets in.
func TestE2EListenerCapsPendingPerHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true, MaxPendingPerHost: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown() }()
	held := make(chan Conn, 16)
	go func() {
		for {
			c, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			held <- c
		}
	}()
	d := &Dialer{Pin: id.Pin(), NoQUIC: true}
	ok := 0
	var conns []Conn
	for range 3 {
		c, err := d.Dial(ctx, ln.Addr().String())
		if err == nil {
			ok++
			conns = append(conns, c)
		}
	}
	if ok != 3 {
		t.Fatalf("%d connections from one address got through, want 3", ok)
	}
	if _, err := d.dialOnce(ctx, ln.Addr().String()); !errors.Is(err, ErrDialRefused) {
		t.Fatalf("a dial over the cap gives %v, want ErrDialRefused", err)
	}
	c, err := d.Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatalf("a dial over the cap never got a place: %v", err)
	}
	conns = append(conns, c)
	open := 0
	for range 4 {
		sc := <-held
		select {
		case <-sc.Context().Done():
		case <-time.After(300 * time.Millisecond):
			open++
		}
	}
	if open != 3 {
		t.Fatalf("%d connections from one address stay open, want 3", open)
	}
	for _, c := range conns {
		_ = c.CloseWithError(0, "")
	}
}
