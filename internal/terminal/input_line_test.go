package terminal

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type stuckPty struct {
	nopPty
	open chan struct{}
	err  error
	mu   sync.Mutex
	got  []byte
}

func (p *stuckPty) Write(b []byte) (int, error) {
	<-p.open
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return 0, p.err
	}
	p.got = append(p.got, b...)
	return len(b), nil
}

// TestAPaneThatDoesNotReadHoldsNoKey pins that a key to a pane whose program
// does not read its input gives the caller back at once, and that the pane
// still gets every byte in order when the program reads again.
func TestAPaneThatDoesNotReadHoldsNoKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pty := &stuckPty{open: make(chan struct{})}
		w := &Window{ID: "input-line-stuck", Pty: pty}
		start := time.Now()
		want := bytes.Repeat([]byte("p"), 60_000)
		paste := bytes.Clone(want)
		if err := w.SendInput(paste); err != nil {
			t.Fatal(err)
		}
		clear(paste)
		for i := range 200 {
			key := []byte{byte('a' + i%26)}
			want = append(want, key...)
			if err := w.SendInput(key); err != nil {
				t.Fatal(err)
			}
			key[0] = '!'
		}
		if took := time.Since(start); took > inputStepAside {
			t.Fatalf("201 inputs to a pane that does not read took %v, want %v at most", took, inputStepAside)
		}
		close(pty.open)
		synctest.Wait()
		for _, k := range []string{"x", "y", "z"} {
			want = append(want, k...)
			if err := w.SendInput([]byte(k)); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(pty.got, want) {
			t.Fatalf("the pane got %d bytes, want the %d bytes sent, in order", len(pty.got), len(want))
		}
	})
}

// TestInputForAStuckWindowHasALimit pins that a pane that never reads cannot
// take memory without end, and that a failed write is told to the caller and
// does not stop later input.
func TestInputForAStuckWindowHasALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pty := &stuckPty{open: make(chan struct{})}
		w := &Window{ID: "input-line-full", Pty: pty}
		part := make([]byte, 100_000)
		sent, refused := 0, 0
		for range 20 {
			if w.SendInput(part) != nil {
				refused++
			} else {
				sent += len(part)
			}
		}
		if refused == 0 || sent > inputWaitMax+len(part) {
			t.Fatalf("took %d bytes and refused %d inputs, want at most %d bytes", sent, refused, inputWaitMax+len(part))
		}
		close(pty.open)
		synctest.Wait()
		if len(pty.got) != sent {
			t.Fatalf("the pane got %d bytes, want %d", len(pty.got), sent)
		}

		gone := errors.New("the pane is gone")
		pty.err = gone
		if err := w.SendInput([]byte("k")); !errors.Is(err, gone) {
			t.Fatalf("a failed write gave %v, want %v", err, gone)
		}
		pty.err = nil
		if err := w.SendInput([]byte("k")); err != nil {
			t.Fatalf("the input after a failed write gave %v", err)
		}
	})
}

// TestTwoSendersToOnePaneBothComeBack pins that two callers of one pane each
// get the result of their own write. They once shared it, and the caller whose
// result was taken waited without end.
func TestTwoSendersToOnePaneBothComeBack(t *testing.T) {
	const rounds, each = 4, 4000
	for round := range rounds {
		pty := &stuckPty{open: make(chan struct{})}
		close(pty.open)
		var l inputLine
		var wg sync.WaitGroup
		for s := range 2 {
			wg.Go(func() {
				spin := 0
				for i := range each {
					for range (i*7 + s*13) % 97 * 20 {
						spin++
					}
					if err := l.send(pty, []byte{byte('a' + s)}); err != nil {
						t.Error(err)
					}
				}
			})
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("round %d: a sender does not come back", round)
		}
		l.sending.Lock()
		for writing := true; writing; {
			l.mu.Lock()
			writing = l.writing
			l.mu.Unlock()
		}
		l.sending.Unlock()
		if a, b := bytes.Count(pty.got, []byte("a")), bytes.Count(pty.got, []byte("b")); a != each || b != each {
			t.Fatalf("round %d: the pane got %d and %d bytes, want %d of each", round, a, b, each)
		}
	}
}
