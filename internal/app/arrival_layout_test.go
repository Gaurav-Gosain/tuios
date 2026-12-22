package app

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func arrive(t *testing.T, name string, cols, rows int, viewOnly bool) *OS {
	t.Helper()
	c := session.NewTUIClient()
	c.ViewOnly = viewOnly
	if err := c.Connect("test", cols, rows); err != nil {
		t.Fatalf("connect: %v", err)
	}
	state, err := c.AttachSession(name, false, cols, rows)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	cfg := config.DefaultConfig()
	m := NewOS(OSOptions{
		UserConfig:      cfg,
		KeybindRegistry: config.NewKeybindRegistry(cfg),
		IsDaemonSession: true,
		DaemonClient:    c,
		SessionName:     c.SessionName(),
	})
	t.Cleanup(m.Cleanup)
	m.WireDaemonClient(c)
	c.StartReadLoop()
	m.RestoreAttachedSession(state)
	drainExits(t, m)
	return m
}

func noMotion(t *testing.T) {
	t.Helper()
	prev := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = prev })
}

func (m *OS) handlePending(within time.Duration) int {
	n := 0
	for {
		select {
		case ev := <-m.ClientEventChan:
			m.Update(clientEventMsg(ev))
			n++
		case <-time.After(within):
			return n
		}
	}
}

func shiftPane(r *rig) {
	w := r.win(1)
	w.X, w.Y = r.win(0).X, r.win(0).Y
	w.Resize(r.m.PaneWidth(), r.m.PaneHeight())
	r.m.SyncStateToDaemon()
}

func watchStates(t *testing.T, name string) <-chan *session.SessionState {
	t.Helper()
	states := make(chan *session.SessionState, 256)
	c := joinClient(t, name, holderCols, holderRows)
	c.OnStateSync(func(st *session.SessionState, _, _ string) { states <- st })
	return states
}

func nextNamed(t *testing.T, states <-chan *session.SessionState, name string) (before []*session.SessionState) {
	t.Helper()
	deadline := time.After(rigWait)
	for {
		select {
		case st := <-states:
			for _, w := range st.Windows {
				if w.CustomName == name {
					return before
				}
			}
			before = append(before, st)
		case <-deadline:
			t.Fatalf("no state with the pane name %q arrived", name)
		}
	}
}

// pushAndWait returns when the daemon holds everything the rig pushed. A push
// does not wait for the daemon, and an attach on another connection can pass it.
func pushAndWait(t *testing.T, r *rig, states <-chan *session.SessionState) {
	t.Helper()
	r.win(0).CustomName = "ready"
	r.m.SyncStateToDaemon()
	nextNamed(t, states, "ready")
}

func stateFills(m *OS, st *session.SessionState) bool {
	rects := make([]layout.Rect, 0, len(st.Windows))
	for _, w := range st.Windows {
		rects = append(rects, layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height})
	}
	return layout.Partitions(rects, m.GetBSPBounds(), m.separatorGap())
}

// TestArrivingClientSendsOnlyAChangedLayout attaches a client to a session and
// reads what it sends to the daemon on the way in.
//
// The daemon does not lay panes out. When panes open or close with no client
// on the session, the rectangles it holds have holes or overlaps, and the
// client that arrives next is the first to know the right ones. It has to send
// them. A client that changes nothing, and one that only watches, send nothing.
//
// A rename pushed by the arriving client marks the end of the wait, so "sent
// nothing" is read from an ordered stream and not from a pause.
func TestArrivingClientSendsOnlyAChangedLayout(t *testing.T) {
	for _, mode := range []string{LayoutModeBSP, LayoutModeMasterStack} {
		for _, tc := range []struct {
			what             string
			broken, viewOnly bool
			sends            bool
		}{
			{what: "nothing changed"},
			{what: "a broken layout", broken: true, sends: true},
			{what: "a broken layout, view only", broken: true, viewOnly: true},
		} {
			t.Run(mode+"/"+tc.what, func(t *testing.T) {
				noMotion(t)
				r := newRigSized(t, 4, holderCols, holderRows)
				r.m.ApplyLayoutModeName(mode)
				r.tile()
				r.m.SyncStateToDaemon()
				if tc.broken {
					shiftPane(r)
				}
				states := watchStates(t, r.session)
				pushAndWait(t, r, states)

				first := arrive(t, r.session, holderCols, holderRows, true)
				if got := first.LayoutModeName(); got != mode {
					t.Fatalf("the session is in %s, want %s", got, mode)
				}

				m := arrive(t, r.session, holderCols, holderRows, tc.viewOnly)
				if m.tiledLayoutStale() {
					t.Fatal("the arriving client shows a broken layout")
				}
				m.Windows[0].CustomName = "arrived"
				m.SyncStateToDaemon()
				sent := nextNamed(t, states, "arrived")
				if !tc.sends {
					if len(sent) != 0 {
						t.Fatalf("the client sent %d states on the way in, want none", len(sent))
					}
					return
				}
				if len(sent) == 0 {
					t.Fatal("the client laid the panes out and did not tell the daemon")
				}
				if last := sent[len(sent)-1]; !stateFills(m, last) {
					t.Fatalf("the layout sent to the daemon has a hole or an overlap: %+v", last.Windows)
				}
			})
		}
	}
}

// TestTwoSizesSettleOnOneLayout attaches two clients of different sizes to a
// session whose stored layout is broken. Each one answers the states it is
// given, and the exchange has to end with both on the same whole layout.
func TestTwoSizesSettleOnOneLayout(t *testing.T) {
	for _, mode := range []string{LayoutModeBSP, LayoutModeMasterStack} {
		t.Run(mode, func(t *testing.T) {
			noMotion(t)
			r := newRigSized(t, 4, holderCols, holderRows)
			r.m.ApplyLayoutModeName(mode)
			r.tile()
			r.m.SyncStateToDaemon()
			shiftPane(r)
			pushAndWait(t, r, watchStates(t, r.session))
			_ = r.client.Close()

			large := arrive(t, r.session, holderCols, holderRows, false)
			small := arrive(t, r.session, holderCols-30, holderRows-10, false)
			large.Update(tea.WindowSizeMsg{Width: holderCols, Height: holderRows})
			small.Update(tea.WindowSizeMsg{Width: holderCols - 30, Height: holderRows - 10})

			settle := func(what string) {
				t.Helper()
				total := 0
				for {
					n := large.handlePending(300*time.Millisecond) + small.handlePending(300*time.Millisecond)
					if n == 0 {
						return
					}
					if total += n; total > 100 {
						t.Fatalf("%s: the two clients still answer each other after %d events", what, total)
					}
				}
			}
			settle("attach")
			large.Windows[0].CustomName = "renamed"
			large.SyncStateToDaemon()
			settle("rename")

			for i, w := range large.Windows {
				o := small.Windows[i]
				if w.X != o.X || w.Y != o.Y || w.Width != o.Width || w.Height != o.Height {
					t.Errorf("pane %d is %d,%d %dx%d on one client and %d,%d %dx%d on the other",
						i, w.X, w.Y, w.Width, w.Height, o.X, o.Y, o.Width, o.Height)
				}
			}
			if large.tiledLayoutStale() || small.tiledLayoutStale() {
				t.Error("the clients settled on a broken layout")
			}
		})
	}
}
