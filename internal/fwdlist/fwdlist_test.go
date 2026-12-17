package fwdlist

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// After Stop returns, List must not show the forward. The Ports list lists
// again as soon as Stop answers, so a socket that still answers brings the
// stopped row back.
func TestListAfterStopDropsTheForward(t *testing.T) {
	dir, err := os.MkdirTemp("", "fwd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for i := range 50 {
		ctx, cancel := context.WithCancel(context.Background())
		unlist, err := Serve(ctx, dir, Record{Host: "build", Port: 5173, Local: 40000 + i, PID: os.Getpid()}, cancel)
		if err != nil {
			t.Fatal(err)
		}
		socks, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
		if len(socks) != 1 {
			t.Fatalf("round %d: %d sockets, want 1", i, len(socks))
		}
		if err := Stop(socks[0]); err != nil {
			t.Fatalf("round %d: stop: %v", i, err)
		}
		if recs := List(dir); len(recs) != 0 {
			t.Fatalf("round %d: List shows %d forwards after Stop returned", i, len(recs))
		}
		unlist()
		cancel()
	}
}

func TestListInLiteralDirectory(t *testing.T) {
	dir, err := os.MkdirTemp("", "fwd[")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	want := Record{Host: "build", Port: 5173, Local: 40000, PID: os.Getpid()}
	unlist, err := Serve(ctx, dir, want, cancel)
	if err != nil {
		t.Fatal(err)
	}
	defer unlist()

	recs := List(dir)
	if len(recs) != 1 || recs[0].Host != want.Host || recs[0].Local != want.Local {
		t.Fatalf("List(%q) = %+v, want the running forward %s:%d", dir, recs, want.Host, want.Local)
	}
}

// TestStopIsAnsweredBeforeTheForwardStops holds the order a tuios forward
// needs: its stop function ends the process, so the answer to Stop must be
// written before stop runs, or Stop reads no answer and reports a failure.
func TestStopIsAnsweredBeforeTheForwardStops(t *testing.T) {
	dir, err := os.MkdirTemp("", "fwd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answered := make(chan struct{})
	inOrder := make(chan bool, 1)
	stop := func() {
		select {
		case <-answered:
			inOrder <- true
		case <-time.After(time.Second):
			inOrder <- false
		}
	}
	unlist, err := Serve(ctx, dir, Record{Host: "build", Port: 5173, Local: 40000, PID: os.Getpid()}, stop)
	if err != nil {
		t.Fatal(err)
	}
	defer unlist()
	socks, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
	if len(socks) != 1 {
		t.Fatalf("%d sockets, want 1", len(socks))
	}
	if err := Stop(socks[0]); err != nil {
		t.Fatalf("stop: %v", err)
	}
	close(answered)
	if !<-inOrder {
		t.Fatal("ASSERTION: the forward stopped before Stop had its answer")
	}
}
