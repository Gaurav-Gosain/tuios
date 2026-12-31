package session

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
)

type pipeGapSink chan string

func (s pipeGapSink) Write(b []byte) (int, error) {
	s <- string(b)
	return len(b), nil
}

func (s pipeGapSink) Close() error { return nil }

func TestPanePipeDeliversLiveOutputAfterReplay(t *testing.T) {
	p := queuePTY()
	p.ctx = t.Context()
	sink := make(pipeGapSink, 3)
	pp := &panePipe{pty: p, subID: "pipe", kind: pipeKindCommand, stdin: sink, stop: make(chan string, 1)}
	if err := pp.subscribe(); err != nil {
		t.Fatal(err)
	}
	for range ring.QueueSlots {
		p.feedRing([]byte("a"))
	}
	p.feedRing([]byte("replay"))
	if !pp.sub.gapped.Load() {
		t.Fatal("The test did not fill the queue.")
	}
	done := make(chan struct{})
	go func() {
		pp.loop()
		close(done)
	}()
	defer func() {
		pp.end("test")
		<-done
		p.Unsubscribe(pp.subID)
	}()
	check := func(want string) {
		t.Helper()
		select {
		case got := <-sink:
			if got != want {
				t.Fatalf("Unexpected pipe output. Received %d bytes and expected %d.", len(got), len(want))
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("The pipe did not deliver %d bytes.", len(want))
		}
	}
	check(strings.Repeat("a", ring.QueueSlots))
	check("replay")
	p.feedRing([]byte("live"))
	check("live")
}
