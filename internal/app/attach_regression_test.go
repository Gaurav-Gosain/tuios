package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	uv "github.com/charmbracelet/ultraviolet"
)

type attachTap struct {
	loadFallbackTap
	seen map[string]bool
}

func (a *attachTap) Snapshot(id string, st *session.TerminalState) {
	a.seen[id] = st != nil && len(st.PackedScrollback) > 0
}

func TestAttachImmediateReaders(t *testing.T) {
	name, cols, rows := setupAttachPanesDaemon(t, 4, 2)
	for _, mode := range []string{"wheel", "tap", "explicit", "graphics", "switch"} {
		t.Run(mode, func(t *testing.T) {
			c := session.NewTUIClient()
			if err := c.Connect("test", cols, rows); err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			state, err := c.AttachSession(name, false, cols, rows)
			if err != nil {
				t.Fatal(err)
			}
			c.StartReadLoop()
			m := NewOS(OSOptions{IsDaemonSession: true, DaemonClient: c, SessionName: name, Width: cols, Height: rows})
			defer m.Cleanup()
			tap := &attachTap{seen: map[string]bool{}}
			switch mode {
			case "tap":
				m.SetStreamTap(tap)
			case "explicit":
				m.SnapshotScrollback = 300
			case "graphics":
				m.KittyPassthrough = NewKittyPassthroughWithOptions(KittyPassthroughOptions{ForceEnable: true, Output: io.Discard})
			}
			if err := m.RestoreFromState(state); err != nil {
				t.Fatal(err)
			}
			if err := m.RestoreTerminalStates(); err != nil {
				t.Fatal(err)
			}
			if err := m.SetupPTYOutputHandlers(); err != nil {
				t.Fatal(err)
			}
			if mode == "switch" {
				m.ensurePanePrimeChan()
				m.SwitchToWorkspace(2)
			}
			for _, w := range m.Windows {
				w.RLockIO()
				local := w.Terminal.ScrollbackLen()
				var missing bool
				if mode == "wheel" && w.Workspace == 1 {
					missing = w.ScrollbackLine(w.ScrollbackLen()-1) == nil
				}
				w.RUnlockIO()
				switch mode {
				case "wheel":
					if missing {
						t.Error("first wheel row needs a round trip")
					}
				case "tap":
					if !tap.seen[w.PTYID] {
						t.Errorf("workspace %d has no tap snapshot", w.Workspace)
					}
				case "explicit":
					if local != 300 {
						t.Errorf("workspace %d has %d local rows, want 300", w.Workspace, local)
					}
				case "graphics":
					if local < 1000 || !screenContainsText(w, "ATTACH20_READY") {
						t.Errorf("workspace %d lacks the graphics snapshot or its history", w.Workspace)
					}
				case "switch":
					if w.Workspace == 2 && !screenContainsText(w, "ATTACH20_READY") {
						t.Error("blank pane before the first stream reply")
					}
				}
			}
		})
	}
}

func TestPrimeWorkersStopOnDetach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &OS{DaemonClient: session.NewTUIClient()}
		ch := m.ensurePanePrimeChan()
		for range cap(ch) {
			ch <- panePrimedMsg{}
		}
		for range 100 {
			m.fetchPanePrime(&terminal.Window{PTYID: "closed"}, true, nil)
		}
		synctest.Wait()
		m.signalStop()
		synctest.Wait()
		received := 0
		for {
			select {
			case <-ch:
				received++
			default:
				if received > cap(ch) {
					t.Errorf("%d workers still blocked after detach", received-cap(ch))
				}
				return
			}
		}
	})
}

func TestPrimeForMovedPane(t *testing.T) {
	w := newTestWindow(t, "moved", 60, 20)
	m := newTestOS(w)
	m.CurrentWorkspace = 1
	m.DaemonClient = session.NewTUIClient()
	m.SubscribedPTYs = map[string]bool{}
	w.Workspace = 2
	m.applyPanePrime(panePrimedMsg{client: m.DaemonClient, windowID: w.ID, ptyID: w.PTYID, state: &session.TerminalState{Width: w.ContentWidth(), Height: w.ContentHeight(), IsAltScreen: true}})
	if w.IsAltScreen() || w.StreamOwnsSize() {
		t.Error("applied a late reply after the pane moved away")
	}
}

func TestAttachHistoryJoin(t *testing.T) {
	r := newRig(t, 1)
	id := r.win(0).PTYID
	r.feedPTY(id, `i=1; while [ $i -le 1500 ]; do echo "ROW-$i"; i=$((i+1)); done; echo JOIN-""DONE`, "JOIN-DONE")
	r.detach()
	r.attach()
	w := r.winByPTY(id)
	r.feedPTY(id, `printf 'MORE-A\nMORE-B\nMORE-''DONE\n'`, "MORE-DONE")
	r.settle()
	compareSides(t, r, id)
	st, err := r.daemonCells(id, 2000)
	if err != nil {
		t.Fatal(err)
	}
	w.RLockIO()
	n := w.ScrollbackLen()
	hr := w.ReadHistory(0, n)
	w.RUnlockIO()
	if n != len(st.Scrollback) || hr == nil {
		t.Fatalf("got %d rows, want %d with remote history", n, len(st.Scrollback))
	}
	got := make([]string, 0, n)
	if err := hr.Rows(t.Context(), func(i int, l uv.Line, _, _ bool) {
		if i != len(got) {
			t.Fatalf("row %d after %d", i, len(got))
		}
		got = append(got, strings.TrimRight(l.String(), " "))
	}); err != nil {
		t.Fatal(err)
	}
	w.RLockIO()
	defer w.RUnlockIO()
	for i := len(got); i < n; i++ {
		got = append(got, strings.TrimRight(w.ScrollbackLine(i).String(), " "))
	}
	for i, line := range st.Scrollback {
		if want := stateRow(line); got[i] != want {
			t.Fatalf("history row %d = %q, want %q", i, got[i], want)
		}
	}
}

func TestAttachGrowAtBottom(t *testing.T) {
	r := newRigSized(t, 1, 100, 30)
	id := r.win(0).PTYID
	r.feedPTY(id, `i=1; while [ $i -le 500 ]; do echo "ROW-$i"; i=$((i+1)); done; echo GROW-""DONE`, "GROW-DONE")
	r.detach()
	r.attach()
	w := r.winByPTY(id)
	w.Resize(w.Width, w.Height+100)
	r.settle()
	compareSides(t, r, id)
}

func TestAttachUnnumberedHistory(t *testing.T) {
	name, cols, rows := setupAttachPanesDaemon(t, 4, 2)
	real := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "tuios", "tuios.sock")
	dir := testutil.RuntimeDir(t)
	startAttachProxy(t, filepath.Join(dir, "tuios", "tuios.sock"), real, 0, func(fromDaemon bool, msg *session.Message) *session.Message {
		if fromDaemon && msg.Type == session.MsgTerminalState {
			var p session.TerminalStatePayload
			if err := msg.ParsePayload(&p); err != nil || p.State == nil {
				return msg
			}
			p.State.ScrollbackNumbered = false
			p.State.ScrollbackBase = 0
			out, err := session.NewMessage(session.MsgTerminalState, &p)
			if err != nil {
				return msg
			}
			out.ReqID = msg.ReqID
			return out
		}
		return msg
	})
	t.Setenv("XDG_RUNTIME_DIR", dir)
	m, c := attachTestClient(t, name, cols, rows, 0)
	defer closeTestClient(m, c)
	for _, w := range m.Windows {
		if n := w.ScrollbackLenSync(); n != 1000 {
			t.Errorf("workspace %d has %d rows, want the default 1000", w.Workspace, n)
		}
	}
}
