package trplink

import (
	"context"
	"io"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"
)

// TestRunSendsBeforeThePeerAnswers checks that an attach does not wait a
// round trip for the peer's first frame before it sends its own messages.
// The peer here never writes.
func TestRunSendsBeforeThePeerAnswers(t *testing.T) {
	a, b := streamPair(t)
	ctx := t.Context()
	out := NewOutbox(1 << 20)
	if err := out.Add(Message{Data: []byte("hello")}); err != nil {
		t.Fatal(err)
	}
	var in Inbox
	go func() { _ = Run(ctx, a, out, &in, func(Message) error { return nil }) }()

	_ = b.SetReadDeadline(time.Now().Add(3 * time.Second))
	r := frame.NewReader(b)
	for {
		f, err := readAttach(r)
		if err != nil {
			t.Fatalf("no message came before the peer answered: %v", err)
		}
		if f.Seq == 0 {
			continue
		}
		if f.Seq != 1 || string(f.Data) != "hello" {
			t.Fatalf("frame seq %d %q, want seq 1 hello", f.Seq, f.Data)
		}
		return
	}
}

// TestRunResumeDeliversEachMessageOnce loses the second message in a cut:
// the peer gets only the first frame of the first link. The next Run must
// send the second message again, and the peer must take each message once
// and in order.
func TestRunResumeDeliversEachMessageOnce(t *testing.T) {
	out := NewOutbox(1 << 20)
	var aIn, bIn Inbox
	bOut := NewOutbox(1 << 20)
	got := make(chan string, 16)
	deliver := func(m Message) error {
		got <- string(m.Data)
		return nil
	}
	run := func(hold bool) (cancel func()) {
		a, b := streamPair(t)
		var bs transport.Stream = b
		if hold {
			bs = holdAfterFirst(t, b)
		}
		ctx, c := context.WithCancel(context.Background())
		go func() { _ = Run(ctx, a, out, &aIn, func(Message) error { return nil }) }()
		go func() { _ = Run(ctx, bs, bOut, &bIn, deliver) }()
		return func() {
			c()
			_ = a.Close()
			_ = b.Close()
		}
	}
	next := func() string {
		select {
		case s := <-got:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no message")
			return ""
		}
	}

	for _, s := range []string{"one", "two"} {
		if err := out.Add(Message{Data: []byte(s)}); err != nil {
			t.Fatal(err)
		}
	}
	cut := run(true)
	if s := next(); s != "one" {
		t.Fatalf("the first link delivered %q, want one", s)
	}
	cut()
	if bIn.Received() != 1 {
		t.Fatalf("after the cut the peer has seq %d, want 1", bIn.Received())
	}
	if err := out.Add(Message{Data: []byte("three")}); err != nil {
		t.Fatal(err)
	}
	cut = run(false)
	defer cut()
	for _, want := range []string{"two", "three"} {
		if s := next(); s != want {
			t.Fatalf("after the resume the peer took %q, want %s", s, want)
		}
	}
	select {
	case s := <-got:
		t.Fatalf("the peer took %q again", s)
	case <-time.After(300 * time.Millisecond):
	}
	if bIn.Received() != 3 {
		t.Fatalf("peer received seq %d, want 3", bIn.Received())
	}
}

type heldStream struct {
	tcpStream
	r *io.PipeReader
}

func (s heldStream) Read(p []byte) (int, error) { return s.r.Read(p) }

func holdAfterFirst(t *testing.T, s tcpStream) transport.Stream {
	t.Helper()
	pr, pw := io.Pipe()
	go func() {
		r := frame.NewReader(s)
		w := frame.NewWriter(pw)
		for {
			f, err := r.Next()
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			var a msg.Attach
			if f.Type == frame.TypeAttach && a.Unmarshal(f.Body) == nil && a.Seq > 1 {
				continue
			}
			if err := w.WriteFrame(f.Type, f.Body); err != nil {
				return
			}
		}
	}()
	return heldStream{tcpStream: s, r: pr}
}
