package session

import (
	"context"
	"testing"
	"time"
)

func setupOutputHoldFixture(t *testing.T) (*Daemon, *Session, *PTY, string) {
	t.Helper()
	d, sess := newTestDaemonSession(t)
	pty := benchPTY(0)
	pty.ctx, pty.cancel = context.WithCancel(context.Background())
	pty.ID = "hold-pty-0000000000000000000000001"
	winID := "hold-win-1"
	sess.ptysMu.Lock()
	sess.ptys[pty.ID] = pty
	sess.ptysMu.Unlock()
	t.Cleanup(func() {
		pty.stopScreenSettle()
		sess.ptysMu.Lock()
		delete(sess.ptys, pty.ID)
		sess.ptysMu.Unlock()
		pty.cancel()
	})
	return d, sess, pty, winID
}

func TestOutputHoldWindowIdleNotDelayed(t *testing.T) {
	d, sess, pty, winID := setupOutputHoldFixture(t)

	outSub := d.events.subscribe(eventFilter{
		session: sess.Name(),
		sess:    sess,
		ptyID:   pty.ID,
		types:   map[string]bool{EventOutput: true},
	}, defaultEventQueue)
	defer d.events.unsubscribe(outSub)

	deadline := make(chan struct{})
	defer close(deadline)
	done := make(chan time.Time, 1)
	go func() {
		_, verr := d.waitWindowIdle(sess, pty, winID, 200, deadline)
		if verr == nil {
			done <- time.Now()
		}
	}()

	time.Sleep(30 * time.Millisecond)
	now1 := time.Now()
	pty.outputTick.Store(quietTick(now1))
	pty.lastOutput.Store(now1.UnixNano())
	d.handleOutputEvent(sess, pty.ID, winID, 5)
	if !pty.screenLookSet.Load() {
		t.Fatal("expected output hold to be active")
	}

	time.Sleep(20 * time.Millisecond)
	write2 := time.Now()
	pty.outputTick.Store(quietTick(write2))
	pty.lastOutput.Store(write2.UnixNano())
	d.handleOutputEvent(sess, pty.ID, winID, 7)

	var total int
	var flushedAt time.Time
	flushLimit := time.After(250 * time.Millisecond)
	for total < 12 {
		select {
		case ev := <-outSub.ch:
			total += ev.Bytes
			flushedAt = time.Now()
		case <-flushLimit:
			t.Fatalf("held output did not flush in 250ms: got %d of 12 bytes", total)
		}
	}
	if lag := flushedAt.Sub(write2); lag > 150*time.Millisecond {
		t.Fatalf("held output flushed %v after second write, want <= 150ms", lag)
	}

	select {
	case answeredAt := <-done:
		late := answeredAt.Sub(write2) - 200*time.Millisecond
		if late < -10*time.Millisecond || late > 100*time.Millisecond {
			t.Fatalf("window-idle answered %v past due time, want within 100ms", late)
		}
	case <-time.After(time.Second):
		t.Fatal("window-idle timed out")
	}
}

func TestOutputHoldFlushesBeforeExitAndClose(t *testing.T) {
	for _, kind := range []string{EventWindowExit, EventWindowClosed} {
		t.Run(kind, func(t *testing.T) {
			d, sess, pty, winID := setupOutputHoldFixture(t)

			sub := d.events.subscribe(eventFilter{
				session: sess.Name(),
				sess:    sess,
				types:   map[string]bool{EventOutput: true, EventWindowExit: true, EventWindowClosed: true},
			}, defaultEventQueue)
			defer d.events.unsubscribe(sub)

			pty.lastOutput.Store(time.Now().UnixNano())
			d.handleOutputEvent(sess, pty.ID, winID, 5)

			time.Sleep(15 * time.Millisecond)
			pty.lastOutput.Store(time.Now().UnixNano())
			d.handleOutputEvent(sess, pty.ID, winID, 7)

			if kind == EventWindowClosed {
				pty.stopScreenSettle()
			}
			d.handleSessionEvent(sess, sess.ID, SessionEvent{Type: kind, Window: winID, PTYID: pty.ID})

			var gotBytes int
			var order []string
			limit := time.After(time.Second)
			for {
				select {
				case ev := <-sub.ch:
					order = append(order, ev.Type)
					if ev.Type == EventOutput {
						gotBytes += ev.Bytes
					}
					if ev.Type == kind {
						if gotBytes != 12 {
							t.Fatalf("bytes before %s = %d, want 12 (events: %v)", kind, gotBytes, order)
						}
						return
					}
				case <-limit:
					t.Fatalf("timed out waiting for %s (got bytes=%d events=%v)", kind, gotBytes, order)
				}
			}
		})
	}
}
