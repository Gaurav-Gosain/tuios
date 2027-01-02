package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func linkedModel(t *testing.T, m *OS) chan *session.SessionState {
	t.Helper()
	m.AttachedHost = "link"
	if !m.previewPanes() {
		t.Fatal("missing pane requests")
	}
	m.layoutInstant = true
	m.ApplyLayoutModeName(LayoutModeBSP)
	m.SetAutoTiling(true)
	m.SyncStateToDaemon()
	updates := make(chan *session.SessionState, 128)
	m.DaemonClient.OnStateSync(func(s *session.SessionState, _, _ string) { updates <- s })
	return updates
}

func settleLinked(t *testing.T, m *OS, updates chan *session.SessionState) {
	t.Helper()
	deadline := time.After(4 * time.Second)
	for m.paneEdits != nil {
		select {
		case state := <-updates:
			if err := m.ApplyStateSync(state); err != nil {
				t.Fatal(err)
			}
		case <-deadline:
			t.Fatal("pane command has no answer")
		}
	}
}

func queueMarker(t *testing.T, m *OS, marker string) string {
	t.Helper()
	w := m.GetFocusedWindow()
	if w == nil || !m.openingPane(w.ID) || w.PTYID != "" {
		t.Fatal("no preview")
	}
	data := []byte("printf 'linked%s\\n' ")
	for _, b := range append(data, []byte(marker+"\n")...) {
		if err := w.SendInput([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
	return w.ID
}

func TestLinkConcurrentSplits(t *testing.T) {
	r := newRigSized(t, 1, 140, 46)
	a := r.m
	ua := linkedModel(t, a)
	b, _ := attachClientOS(t, r.session, 102, 32, false)
	ub := linkedModel(t, b)
	old := a.Windows[0].PTYID
	a.SplitFocusedVertical()
	b.SplitFocusedHorizontal()
	aid := queueMarker(t, a, "alpha")
	bid := queueMarker(t, b, "beta")
	if aid == bid {
		t.Fatal("same request")
	}
	settleLinked(t, a, ua)
	settleLinked(t, b, ub)
	ap, bp := a.GetFocusedWindow().PTYID, b.GetFocusedWindow().PTYID
	if ap == bp || ap == old || bp == old {
		t.Fatal("pane identity changed")
	}
	r.waitDaemonShows(ap, "linkedalpha")
	r.waitDaemonShows(bp, "linkedbeta")
	if r.daemonShows(old, "linked") || r.daemonShows(ap, "linkedbeta") || r.daemonShows(bp, "linkedalpha") {
		t.Fatal("misdirected input")
	}
}

func TestLinkEdits(t *testing.T) {
	r := newRigSized(t, 1, 140, 46)
	m := r.m
	if m.previewPanes() {
		t.Fatal("local preview")
	}
	updates := linkedModel(t, m)
	for _, action := range []string{"swap_left", "resize_left", "toggle_zoom", "send_to_workspace_2", "move_and_follow_2", "rotate_split", "cycle_layout"} {
		if m.SendsDaemonAction(action) {
			t.Fatalf("%s waits for the daemon", action)
		}
	}
	m.AddWindow("")
	queueMarker(t, m, "one")
	m.SplitFocusedHorizontal()
	id := queueMarker(t, m, "two")
	if len(m.Windows) != 3 {
		t.Fatal("second split waited")
	}
	if err := m.RenameWindowByID(id, "second"); err != nil || m.GetFocusedWindow().CustomName != "second" {
		t.Fatal("rename waited")
	}
	settleLinked(t, m, updates)
	if len(m.Windows) != 3 || m.GetFocusedWindow().CustomName != "second" {
		t.Fatal("rename lost")
	}
	r.waitDaemonShows(m.Windows[1].PTYID, "linkedone")
	r.waitDaemonShows(m.Windows[2].PTYID, "linkedtwo")
	m.Settings.ConfirmClose = config.ConfirmCloseBusy
	m.Windows[2].ForegroundCmd = "editor"
	if !m.CloseNeedsConfirm(2) {
		t.Fatal("busy pane did not ask")
	}
	m.DeleteWindow(2)
	if len(m.Windows) != 2 {
		t.Fatal("close waited")
	}
	settleLinked(t, m, updates)
	if len(m.Windows) != 2 {
		t.Fatal("close reverted")
	}
	left := m.Windows[0]
	x := left.X
	m.SwapWindowsInstant(0, 1)
	if left.X == x {
		t.Fatal("swap waited")
	}
	m.FocusWindow(0)
	width := left.Width
	m.ResizeFocusedWindowWidth(4)
	if left.Width == width {
		t.Fatal("resize waited")
	}
	m.ToggleZoom()
	if !m.GetFocusedWindow().Zoomed {
		t.Fatal("zoom waited")
	}
	m.ToggleZoom()
	m.MoveWindowToWorkspaceAndFollow(m.FocusedWindow, 2)
	if m.CurrentWorkspace != 2 || m.GetFocusedWindow().Workspace != 2 {
		t.Fatal("move waited")
	}
	m.SwitchToWorkspace(1)
	if m.CurrentWorkspace != 1 {
		t.Fatal("switch waited")
	}
	m.EnableMasterStackLayout()
	if !m.inMasterStack() {
		t.Fatal("layout waited")
	}
}

func TestLinkRefusal(t *testing.T) {
	r := newRig(t, 1)
	m := r.m
	updates := linkedModel(t, m)
	old := m.GetFocusedWindow()
	m.AddWindow("", "/no/such/program/tuios-test")
	queueMarker(t, m, "refused")
	settleLinked(t, m, updates)
	if len(m.Windows) != 1 || m.GetFocusedWindow() != old || m.dropped == nil {
		t.Fatal("refusal did not restore the pane and guard the next key")
	}
	if r.daemonShows(old.PTYID, "linked") {
		t.Fatal("the old pane got the refused input")
	}
}

func TestLinkReattach(t *testing.T) {
	for _, upgrade := range []bool{false, true} {
		t.Run(fmt.Sprint(upgrade), func(t *testing.T) {
			r := newRig(t, 1)
			m := r.m
			updates := linkedModel(t, m)
			m.SplitFocusedVertical()
			id := queueMarker(t, m, "resume")
			deadline := time.After(4 * time.Second)
			for {
				select {
				case state := <-updates:
					if requestedPane(state, id) == nil {
						continue
					}
				case <-deadline:
					t.Fatal("pane never opened")
				}
				break
			}
			m.unsent.hold(r.client, false)
			c := session.NewTUIClient()
			if err := c.Connect("test", rigCols, rigRows); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			state, err := c.AttachSession(r.session, false, rigCols, rigRows)
			if err != nil {
				t.Fatal(err)
			}
			real := requestedPane(state, id)
			if real == nil {
				t.Fatal("lost the request on attach")
			}
			if upgrade {
				m.resumeOnNewDaemon(c, state, nil)
			} else {
				m.hostReconnect = &hostReconnect{host: "link", since: time.Now()}
				m.resumeOnHost(c, state)
			}
			if m.GetFocusedWindow().ID != real.ID || m.paneEdits != nil {
				t.Fatal("lost focus")
			}
			r.waitDaemonShows(real.PTYID, "linkedresume")
			if r.daemonShows(m.Windows[0].PTYID, "linkedresume") {
				t.Fatal("input went to original pane")
			}
		})
	}
}

func TestLinkOpeningInput(t *testing.T) {
	var q openingInput
	data := []byte("a")
	if err := q.write(data); err != nil {
		t.Fatal(err)
	}
	data[0] = 'b'
	if err := q.write(data); err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	if err := q.bind(func(b []byte) error { _, err := got.Write(b); return err }); err != nil {
		t.Fatal(err)
	}
	if err := q.write([]byte("c")); err != nil || got.String() != "abc" {
		t.Fatal("input order")
	}
}

func TestReconnectKeepsPasteSeparateFromEnter(t *testing.T) {
	var u unsentInput
	u.hold(nil, false)
	for _, frame := range []string{"\x1b[200~build\x1b[201~", "\r"} {
		if kept, err := u.keep("pane", []byte(frame), false); !kept || err != nil {
			t.Fatalf("Could not keep input: %v", err)
		}
	}
	if len(u.Pieces) != 2 || string(u.Pieces[1].Data) != "\r" {
		t.Fatalf("Expected two separate frames, got %q", u.Pieces)
	}
}

// A pane on another machine opens with the same motion as a local one, and the
// answer of the daemon does not cut it short.
func TestLinkedPaneOpensWithMotion(t *testing.T) {
	r := newRigSized(t, 1, 140, 46)
	m := r.m
	updates := linkedModel(t, m)
	m.layoutInstant = false
	m.Settings.Motion = config.MotionFull
	now := time.Now()
	m.clock = func() time.Time { return now }
	m.msgClock = now
	m.SplitFocusedVertical()
	preview := m.GetFocusedWindow()
	a := m.snapInFlight(preview)
	if a == nil {
		t.Fatal("the new pane has no motion")
	}
	if m.snapInFlight(m.Windows[0]) == nil {
		t.Error("the pane beside it has no motion")
	}
	end := [4]int{a.EndX, a.EndY, a.EndWidth, a.EndHeight}
	now = now.Add(a.Duration / 4)
	m.UpdateAnimations()
	at := [4]int{preview.X, preview.Y, preview.Width, preview.Height}
	if at == end {
		t.Fatal("the pane was at its place after a quarter of the motion")
	}
	settleLinked(t, m, updates)
	w := m.GetFocusedWindow()
	if w == preview || w.PTYID == "" {
		t.Fatal("the daemon has not answered")
	}
	if got := [4]int{w.X, w.Y, w.Width, w.Height}; got != at {
		t.Errorf("the answer moved the pane from %v to %v", at, got)
	}
	if m.snapInFlight(w) == nil {
		t.Fatal("the answer stopped the motion")
	}
	now = now.Add(a.Duration)
	m.UpdateAnimations()
	if got := [4]int{w.X, w.Y, w.Width, w.Height}; got != end {
		t.Errorf("the pane stopped at %v, want %v", got, end)
	}
	if w.Terminal.Width() != w.ContentWidth() || w.Terminal.Height() != w.ContentHeight() {
		t.Errorf("the terminal is %dx%d, want %dx%d", w.Terminal.Width(), w.Terminal.Height(), w.ContentWidth(), w.ContentHeight())
	}
}
