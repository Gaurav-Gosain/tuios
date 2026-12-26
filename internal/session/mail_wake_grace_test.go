package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func clockMailPane(t *testing.T) *mailPane {
	t.Helper()
	t.Cleanup(useResurrectionDir(t.TempDir()))
	d := NewDaemon(&DaemonConfig{DisableAutoRestore: true})
	t.Cleanup(d.cancel)
	d.queue.rest = time.Hour
	d.SetMailWake(true)
	t.Cleanup(func() { d.SetMailWake(false) })
	sess, err := d.manager.CreateSession("proof", nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Stop)
	if err := sess.mutateState(func(st *SessionState) error {
		st.Windows = []WindowState{{ID: "agent", AgentState: AgentStateIdle, AgentStateAt: time.Now().UnixNano()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return &mailPane{d: d, sess: sess, window: "agent", lead: "lead"}
}

func TestALeaseRetryGivesNewMailItsOwnGrace(t *testing.T) {
	for _, outcome := range []string{"unread", "read"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := clockMailPane(t)
				b := p.d.agents
				start := time.Now()
				check := func(at time.Duration, want int) {
					t.Helper()
					time.Sleep(time.Until(start.Add(at)))
					synctest.Wait()
					if got := p.d.queue.count(p.window); got != want {
						t.Fatalf("at %s the queue has %d wakes, want %d", at, got, want)
					}
				}
				first := p.mail("first")
				check(4*time.Second, 0)
				_, fresh, token := b.takeNotice(p.sess.ID, p.window, false, true)
				if !fresh || token == 0 {
					t.Fatal("missing lease")
				}
				check(5*time.Second, 0)
				check(5100*time.Millisecond, 0)
				if !b.commitNotice(p.window, token) {
					t.Fatal("the hook could not commit")
				}
				p.readNewest(t, first)
				check(6900*time.Millisecond, 0)
				second := p.mail("second")
				check(7*time.Second, 0)
				check(8*time.Second, 0)
				want := 1
				if outcome == "read" {
					p.readNewest(t, second)
					want = 0
				}
				check(11900*time.Millisecond-time.Nanosecond, 0)
				check(11900*time.Millisecond, want)
			})
		})
	}
}

func TestWakeLeaseDeadline(t *testing.T) {
	for _, outcome := range []string{"expired", "committed", "read"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := clockMailPane(t)
				b := p.d.agents
				p.mail("leased")
				time.Sleep(4 * time.Second)
				_, fresh, token := b.takeNotice(p.sess.ID, p.window, false, true)
				if !fresh || token == 0 {
					t.Fatal("missing lease")
				}
				time.Sleep(time.Second)
				synctest.Wait()
				w := &p.d.mailWake
				w.mu.Lock()
				pane := w.panes[p.window]
				armed := pane != nil && pane.timer != nil
				w.mu.Unlock()
				if !armed || p.d.queue.count(p.window) != 0 {
					t.Fatal("the lease needs one pending timer and an empty queue")
				}
				want := 0
				switch outcome {
				case "expired":
					want = 1
				case "committed":
					if !b.commitNotice(p.window, token) {
						t.Fatal("the hook could not commit")
					}
				case "read":
					if r := b.collect(p.sess.ID, readQuery{inbox: p.window, unreadOnly: true}); r.MarkedRead != 1 {
						t.Fatal("the mail was not read")
					}
				}
				time.Sleep(2*time.Second - time.Nanosecond)
				synctest.Wait()
				if n := p.d.queue.count(p.window); n != 0 {
					t.Fatalf("got %d wakes before expiry", n)
				}
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				if got := p.d.queue.count(p.window); got != want {
					t.Fatalf("got %d wakes at expiry, want %d", got, want)
				}
			})
		})
	}
}

func TestReplacedWakeTimerLeavesTheNewPaneAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := clockMailPane(t)
		p.mail("old")
		w := &p.d.mailWake
		w.mu.Lock()
		old := w.panes[p.window].timer
		w.mu.Unlock()
		p.d.SetMailWake(false)
		p.d.SetMailWake(true)
		p.mail("new")
		p.d.mailWakeLook(p.window, old)
		w.mu.Lock()
		defer w.mu.Unlock()
		if rec := w.panes[p.window]; rec == nil || rec.timer == nil || rec.timer == old || rec.entry != nil {
			t.Error("the old timer changed the new pane")
		}
	})
}

func TestAnExpeditedTimerCannotHurryOrdinaryMail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := clockMailPane(t)
		w := &p.d.mailWake
		w.mu.Lock()
		w.recent = map[string]time.Time{p.window: time.Now()}
		w.mu.Unlock()
		id := p.mail("child")
		p.d.hurryMailWake(p.window, id)
		p.readNewest(t, id)
		time.Sleep(4900 * time.Millisecond)
		p.mail("ordinary")
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if n := p.d.queue.count(p.window); n != 0 {
			t.Fatalf("the expedited timer queued %d ordinary wakes after 100 ms", n)
		}
		time.Sleep(25*time.Second - time.Nanosecond)
		synctest.Wait()
		if n := p.d.queue.count(p.window); n != 0 {
			t.Fatalf("queued %d ordinary wakes during the gap", n)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		p.queuedWake(t)
	})
}

func TestUnreadChildMailKeepsItsShortGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := clockMailPane(t)
		w := &p.d.mailWake
		w.mu.Lock()
		w.recent = map[string]time.Time{p.window: time.Now()}
		w.mu.Unlock()
		time.Sleep(time.Second)
		id := p.mail("child")
		p.d.hurryMailWake(p.window, id)
		time.Sleep(4*time.Second - time.Nanosecond)
		synctest.Wait()
		if n := p.d.queue.count(p.window); n != 0 {
			t.Fatalf("got %d early child wakes", n)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		p.queuedWake(t)
	})
}
