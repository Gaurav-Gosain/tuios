package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type fakePortClock struct {
	now    time.Time
	armed  bool
	fireAt time.Time
	fn     func()
}

func (c *fakePortClock) clock() time.Time { return c.now }

func (c *fakePortClock) after(d time.Duration, fn func()) func() bool {
	c.armed = true
	c.fireAt = c.now.Add(d)
	c.fn = fn
	return func() bool {
		was := c.armed
		c.armed = false
		c.fn = nil
		return was
	}
}

func (c *fakePortClock) fireNext() bool {
	if !c.armed || c.fn == nil {
		return false
	}
	c.now = c.fireAt
	fn := c.fn
	c.armed = false
	c.fn = nil
	fn()
	return true
}

func fakePortSession(n int) (*Session, []string) {
	s := &Session{
		ptys: make(map[string]*PTY, n),
	}
	name := "bench"
	s.name.Store(&name)
	ids := make([]string, n)
	for i := range n {
		id := fmt.Sprintf("w-%02d", i)
		ptyID := fmt.Sprintf("p-%02d", i)
		s.ptys[ptyID] = &PTY{
			ID:   ptyID,
			proc: &os.Process{Pid: 10000 + i},
		}
		ids[i] = id
	}
	return s, ids
}

// TestPortWatchCoalescesFiftyPanesIntoOneTimerAndOneScan holds portWatch to
// three invariants: fifty panes poked together share one timer, scan in one
// batched pass, and disarm when the shells return to their prompts.
func TestPortWatchCoalescesFiftyPanesIntoOneTimerAndOneScan(t *testing.T) {
	const n = 50
	sess, ids := fakePortSession(n)
	clk := &fakePortClock{now: time.Unix(1_700_000_000, 0)}
	var scanSizes []int
	busy := true
	w := &portWatch{
		clock:       clk.clock,
		after:       clk.after,
		fingerprint: func() (uint64, bool) { return 42, true },
		scanLocal: func(roots map[int]paneProc) (map[int]paneProc, []listenHit) {
			scanSizes = append(scanSizes, len(roots))
			return roots, nil
		},
		busyCheck: func(*portPane) bool { return busy },
	}
	t.Cleanup(w.stop)

	for i, id := range ids {
		w.poke(sess, id, fmt.Sprintf("p-%02d", i), portWatchStartDelay)
	}
	if arms := w.timerArms.Load(); arms != 1 {
		t.Fatalf("poking %d panes armed %d timers, want 1", n, arms)
	}
	if !clk.fireNext() {
		t.Fatal("expected initial timer to be armed")
	}
	if got := w.fpReads.Load(); got != 1 {
		t.Fatalf("first pass read fingerprint %d times, want 1", got)
	}
	if got := w.treeScans.Load(); got != 1 {
		t.Fatalf("first pass ran %d local scans, want 1", got)
	}
	if len(scanSizes) != 1 || scanSizes[0] != n {
		t.Fatalf("first pass scanned %v panes, want [%d]", scanSizes, n)
	}

	if !clk.fireNext() {
		t.Fatal("expected one quiet follow-up timer for busy panes")
	}
	if got := w.fpReads.Load(); got != 2 {
		t.Fatalf("follow-up read fingerprint %d times total, want 2", got)
	}
	if got := w.treeScans.Load(); got != 1 {
		t.Fatalf("unchanged fingerprint ran a tree scan: got %d, want 1", got)
	}
	busy = false
	if !clk.fireNext() || clk.armed {
		t.Fatal("the watcher must stop when all foreground jobs finish")
	}
	if clk.fireNext() {
		t.Fatal("unexpected wakeup at the shell prompt")
	}
}

// TestPortWatchDetectsOpenedAndClosedPortPromptly verifies that stopping timers
// on quiet panes does not delay port open or close notifications.
func TestPortWatchDetectsOpenedAndClosedPortPromptly(t *testing.T) {
	sess, ids := fakePortSession(5)
	clk := &fakePortClock{now: time.Unix(1_700_000_000, 0)}
	sig := uint64(1)
	open := false
	var events []PortSeenPayload
	w := &portWatch{
		clock:       clk.clock,
		after:       clk.after,
		publish:     func(ev PortSeenPayload) { events = append(events, ev) },
		fingerprint: func() (uint64, bool) { return sig, true },
		scanLocal: func(roots map[int]paneProc) (map[int]paneProc, []listenHit) {
			if !open {
				return roots, nil
			}
			return roots, []listenHit{{pid: 10002, port: 8080, addr: "127.0.0.1", comm: "node"}}
		},
		busyCheck: func(*portPane) bool { return false },
	}
	t.Cleanup(w.stop)

	for i, id := range ids {
		w.poke(sess, id, fmt.Sprintf("p-%02d", i), portWatchStartDelay)
	}
	for clk.fireNext() {
	}
	if clk.armed {
		t.Fatal("expected idle panes to disarm")
	}

	sig = 2
	open = true
	w.poke(sess, ids[2], "p-02", portWatchHintDelay)
	if !clk.armed || clk.fireAt.Sub(clk.now) != portWatchHintDelay {
		t.Fatalf("hint poke armed=%v delay=%v, want %v", clk.armed, clk.fireAt.Sub(clk.now), portWatchHintDelay)
	}
	clk.fireNext()
	if len(events) != 1 || !events[0].Open || events[0].Port != 8080 || events[0].Window != ids[2] {
		t.Fatalf("events after open = %+v, want port 8080 open on %s", events, ids[2])
	}
	if !clk.armed {
		t.Fatal("pane with an open port must stay watched for close")
	}

	sig = 3
	open = false
	clk.fireNext()
	if len(events) != 2 || events[1].Open || events[1].Port != 8080 {
		t.Fatalf("events after close = %+v, want port 8080 closed", events)
	}
	for clk.fireNext() {
	}
	if clk.armed {
		t.Fatal("expected portWatch to disarm again after port closed and pane settled")
	}
}

func TestPortWatchDiscardsReplacedPaneScan(t *testing.T) {
	s, ids := fakePortSession(2)
	clk := &fakePortClock{now: time.Unix(1_700_000_000, 0)}
	var events []PortSeenPayload
	w := &portWatch{
		clock: clk.clock, after: clk.after,
		busyCheck:   func(*portPane) bool { return false },
		fingerprint: func() (uint64, bool) { return 1, true },
		publish:     func(ev PortSeenPayload) { events = append(events, ev) },
	}
	defer w.stop()
	w.scanLocal = func(roots map[int]paneProc) (map[int]paneProc, []listenHit) {
		if _, old := roots[10000]; old {
			w.poke(s, ids[0], "p-01", portWatchHintDelay)
			return roots, []listenHit{{pid: 10000, port: 8080}}
		}
		return roots, []listenHit{{pid: 10001, port: 8081}}
	}
	w.poke(s, ids[0], "p-00", 0)
	clk.fireNext()
	clk.fireNext()
	if len(events) != 1 || events[0].Port != 8081 {
		t.Fatalf("the replacement pane received stale ports %v", events)
	}
}

func TestPortWatchFindsSilentLateServer(t *testing.T) {
	s, ids := fakePortSession(1)
	clk := &fakePortClock{now: time.Unix(1_700_000_000, 0)}
	var opened bool
	sig := uint64(1)
	w := &portWatch{
		clock: clk.clock, after: clk.after,
		busyCheck:   func(*portPane) bool { return true },
		publish:     func(ev PortSeenPayload) { opened = ev.Open && ev.Window == ids[0] && ev.Port == 8080 },
		fingerprint: func() (uint64, bool) { return sig, true },
		scanLocal: func(roots map[int]paneProc) (map[int]paneProc, []listenHit) {
			if sig == 1 {
				return roots, nil
			}
			roots[10002] = roots[10000]
			return roots, []listenHit{{pid: 10002, port: 8080, addr: "127.0.0.1", comm: "node"}}
		},
	}
	defer w.stop()
	w.poke(s, ids[0], "p-00", portWatchStartDelay)
	clk.fireNext()
	clk.fireNext()
	sig++
	if !clk.fireNext() || !opened {
		t.Fatal("a server that opened silently after the second scan was never reported")
	}
}

type slowPortHost struct {
	paneFederation
	started chan struct{}
	resume  chan struct{}
}

func (h *slowPortHost) Call(ctx context.Context, _, _ string, _ any) (json.RawMessage, error) {
	close(h.started)
	select {
	case <-h.resume:
		return json.RawMessage(`{"ports":[{"port":8081}]}`), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestRemotePortRequestDoesNotBlockLocalHints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ids := fakePortSession(2)
		host := &slowPortHost{started: make(chan struct{}), resume: make(chan struct{})}
		s.ptys["p-00"] = &PTY{pty: &remotePane{fed: host, id: "far"}}
		var local, remote bool
		w := &portWatch{
			busyCheck:   func(*portPane) bool { return false },
			fingerprint: func() (uint64, bool) { return 1, true },
			scanLocal: func(roots map[int]paneProc) (map[int]paneProc, []listenHit) {
				return roots, []listenHit{{pid: 10001, port: 8080}}
			},
			publish: func(ev PortSeenPayload) {
				switch ev.Window {
				case ids[0]:
					remote = ev.Open
				case ids[1]:
					local = ev.Open
				}
			},
		}
		defer w.stop()
		w.poke(s, ids[0], "p-00", 0)
		<-host.started
		w.poke(s, ids[1], "p-01", portWatchHintDelay)
		time.Sleep(portWatchHintDelay + time.Millisecond)
		synctest.Wait()
		if !local {
			t.Error("the remote call blocked the local hint")
		}
		close(host.resume)
		synctest.Wait()
		if !remote {
			t.Error("the remote port was not reported")
		}
	})
}

type latePortHost struct {
	paneFederation
	listening atomic.Bool
}

func (h *latePortHost) Call(_ context.Context, _, verb string, _ any) (json.RawMessage, error) {
	if verb == "pane-agent" {
		return json.RawMessage(`{"running":true,"pid":42,"shell_pid":40}`), nil
	}
	if h.listening.Load() {
		return json.RawMessage(`{"ports":[{"port":8080}]}`), nil
	}
	return json.RawMessage(`{"ports":[]}`), nil
}

func TestRemotePortWatchWaitsForForeground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ids := fakePortSession(1)
		host := &latePortHost{}
		s.ptys["p-00"] = &PTY{pty: &remotePane{fed: host, id: "far"}}
		var opened bool
		w := &portWatch{publish: func(ev PortSeenPayload) { opened = ev.Open && ev.Port == 8080 }}
		defer w.stop()
		w.poke(s, ids[0], "p-00", portWatchStartDelay)
		time.Sleep(portWatchStartDelay + time.Millisecond)
		synctest.Wait()
		host.listening.Store(true)
		time.Sleep(portWatchRemoteEvery)
		synctest.Wait()
		if !opened {
			t.Fatal("the port watch stopped before the first foreground reply")
		}
	})
}

func TestPortWatchBatchesStaggeredPanes(t *testing.T) {
	s, ids := fakePortSession(50)
	clk := &fakePortClock{now: time.Unix(1700000000, 0)}
	w := &portWatch{
		clock: clk.clock, after: clk.after,
		fingerprint: func() (uint64, bool) { return 1, true },
		scanLocal:   func(roots map[int]paneProc) (map[int]paneProc, []listenHit) { return roots, nil },
		busyCheck:   func(*portPane) bool { return true },
	}
	defer w.stop()
	for i, id := range ids {
		w.poke(s, id, fmt.Sprintf("p-%02d", i), portWatchStartDelay+time.Duration(i)*80*time.Millisecond)
	}
	end := clk.now.Add(25 * time.Second)
	for clk.armed && clk.fireAt.Before(end) {
		clk.fireNext()
	}
	before, checks := w.fpReads.Load(), w.paneChecks.Load()
	end = end.Add(15 * time.Second)
	for clk.armed && clk.fireAt.Before(end) {
		clk.fireNext()
	}
	if n := w.paneChecks.Load() - checks; n != 50 {
		t.Fatalf("checked %d of 50 panes", n)
	}
	if n := w.fpReads.Load() - before; n != 1 {
		t.Fatalf("read the socket table %d times for one round", n)
	}
}
