package federation

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestACanceledCallLeavesTheCallsBehindItAlone: calls to a host wait in line
// on one stream. When the call at the front is canceled, the calls behind it
// must still be answered, and the link must stay up.
func TestACanceledCallLeavesTheCallsBehindItAlone(t *testing.T) {
	hang := make(chan struct{})
	var ran atomic.Int32
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		switch verb {
		case "hello":
			return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
		case "slow":
			<-hang
		case "fast":
			ran.Add(1)
		}
		return map[string]any{}, nil
	})
	t.Cleanup(func() { close(hang) })
	opts := testOptions(proxyDialer(t, stub))
	opts.CallTimeout = 10 * time.Second
	opts.InitialBackoff = 30 * time.Second
	opts.MaxBackoff = 30 * time.Second
	m := managerFor(t, opts, Host{Name: "build", Addr: "unused"})
	ctx, stop := context.WithTimeout(context.Background(), 60*time.Second)
	defer stop()
	if r := m.Reports(ctx)[0]; r.Status != StatusUp {
		t.Fatalf("not up: %+v", r)
	}
	const rounds, behind = 20, 6
	for round := range rounds {
		gone, cancel := context.WithCancel(ctx)
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = m.Call(gone, "build", "slow", nil) })
		time.Sleep(20 * time.Millisecond)
		for range behind {
			wg.Go(func() {
				if _, err := m.Call(ctx, "build", "fast", nil); err != nil {
					t.Errorf("round %d: a call behind the canceled one failed: %v", round, err)
				}
			})
		}
		time.Sleep(20 * time.Millisecond)
		cancel()
		wg.Wait()
		if r := m.Reports(ctx)[0]; r.Status != StatusUp {
			t.Fatalf("round %d: one canceled call took the link down: %s / %s", round, r.Status, r.Reason)
		}
	}
	if n := ran.Load(); n != rounds*behind {
		t.Errorf("the host ran %d calls, want each of %d once", n, rounds*behind)
	}
}
