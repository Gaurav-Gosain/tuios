package trplink

import (
	"context"
	"testing"
	"time"

	"tuios.dev/trp/frame"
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

// TestRunResumeDeliversEachMessageOnce cuts an attach before the peer's ack
// comes, so the next Run sends again what the peer already has. The peer
// must take each message once and in order.
func TestRunResumeDeliversEachMessageOnce(t *testing.T) {
	out := NewOutbox(1 << 20)
	var aIn, bIn Inbox
	bOut := NewOutbox(1 << 20)
	got := make(chan string, 16)
	deliver := func(m Message) error {
		got <- string(m.Data)
		return nil
	}
	run := func() (cancel func()) {
		a, b := streamPair(t)
		ctx, c := context.WithCancel(context.Background())
		go func() { _ = Run(ctx, a, out, &aIn, func(Message) error { return nil }) }()
		go func() { _ = Run(ctx, b, bOut, &bIn, deliver) }()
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
	cut := run()
	if next() != "one" || next() != "two" {
		t.Fatal("the first link did not deliver one and two")
	}
	cut()
	if out.Acked() == 2 {
		t.Log("the ack came before the cut; the resend case did not run")
	}
	if err := out.Add(Message{Data: []byte("three")}); err != nil {
		t.Fatal(err)
	}
	cut = run()
	defer cut()
	if s := next(); s != "three" {
		t.Fatalf("after the resume the peer took %q, want three", s)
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
