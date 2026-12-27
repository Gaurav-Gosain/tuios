package app

import (
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/hostinput"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// A, B and C each run a raw reader. The queued input belongs to the
// previous frame A even when the daemon or another client chooses B or C.
// The peer's choice must survive an attach by a third client.
func TestInputAcrossSwap(t *testing.T) {
	for _, scenario := range []string{"late", "early", "local-before", "local-after", "peer-after", "peer-left", "same-at-attach", "peer-before-draw", "old-protocol", "lost-link", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			r := newRig(t, 3)
			m := r.m
			m.WireDaemonClient(r.client)
			m.ChooseMode(TerminalMode, ModeCauseRestore)
			a := m.FocusedWindow
			b, c := (a+1)%3, (a+2)%3
			ids := windowIDs(m)
			saved := m.WindowState()
			paths := make([]string, 3)
			for i, w := range m.Windows {
				path := t.TempDir() + "/received"
				paths[i] = path
				r.startPTY(w.PTYID, "stty raw -echo && exec cat > '"+path+"'")
				rigWaitUntil(t, "reader ready", func() bool { st, e := os.Stat(path); return e == nil && st.Size() == 0 })
			}
			sendPeer := func(i int) StateSyncMsg {
				st := m.BuildSessionState()
				st.FocusedWindowID = ids[i]
				st.WorkspaceFocus[st.CurrentWorkspace] = ids[i]
				if err := r.ctl.UpdateState(st); err != nil {
					t.Fatal(err)
				}
				return r.awaitStateSync("peer focus", func(msg StateSyncMsg) bool { return msg.State.FocusedWindowID == ids[i] })
			}
			queued := sendPeer(b)
			if scenario != "same-at-attach" {
				m.FocusWindow(b)
				m.noteStateGiven(queued.State)
			}
			if scenario == "early" {
				m.Update(queued)
			}
			if scenario == "old-protocol" {
				queued.State.PushTable = false
				queued.State.PushSeen = nil
			}
			if scenario == "peer-left" {
				_ = r.ctl.Close()
			}
			lost := scenario == "lost-link" || scenario == "expired"
			if lost {
				_ = r.client.Close()
			}
			m.notDrawn = true
			m.TakeWindowState(saved)
			src, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			defer writer.Close()
			in, err := hostinput.NewPaused(src, nil, hostinput.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			m.StartWindowInput(in)
			var newer StateSyncMsg
			wantFocus := b
			if scenario == "peer-before-draw" {
				newer = sendPeer(c)
				wantFocus = c
			}
			m.WindowDrawn()
			local := func() { m.FocusWindow(c); m.SyncStateToDaemon(); wantFocus = c }
			if scenario == "local-before" {
				local()
			}
			if scenario == "peer-after" {
				newer = sendPeer(c)
				m.Update(newer)
				wantFocus = c
			}
			if scenario != "early" {
				m.Update(queued)
			}
			if scenario == "peer-before-draw" {
				m.Update(newer)
			}
			if scenario == "local-after" {
				local()
			}
			send := func(msg tea.Msg, o *OS) (tea.Model, tea.Cmd) {
				var err error
				switch k := msg.(type) {
				case tea.KeyPressMsg:
					err = o.InputWindow().SendInput([]byte(k.Text))
				case tea.PasteMsg:
					if !o.PasteIntoFocused(k.Content) {
						t.Fatal("paste failed")
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				return o, nil
			}
			for _, msg := range []tea.Msg{tea.KeyPressMsg{Text: "ab"}, tea.PasteMsg{Content: "λ534"}, tea.KeyPressMsg{Text: "cd"}} {
				m.dispatchInput(send, msg, m.targetFor(msg))
			}
			joined, _ := attachClientOS(t, r.session, r.cols, r.rows, false)
			if got := joined.inputTarget().Pane; got != ids[wantFocus] {
				t.Fatalf("daemon focus %s, want %s", got, ids[wantFocus])
			}
			if lost {
				st := m.unsent.state()
				if st == nil || len(st.Pieces) != 3 {
					t.Fatalf("held input: %+v", st)
				}
				for _, p := range st.Pieces {
					if p.PTY != m.windowByID(ids[a]).PTYID {
						t.Fatalf("held for wrong PTY: %+v", p)
					}
				}
				if scenario == "expired" {
					m.unsent.Since = time.Now().Add(-11 * time.Second)
				}
				joined.TakeWindowState(m.WindowState())
				if scenario == "expired" && len(joined.Notifications) == 0 {
					t.Fatal("missing expiry warning")
				}
			}
			const payload = "abλ534cd"
			if scenario != "expired" {
				rigWaitUntil(t, "payload in A", func() bool { st, e := os.Stat(paths[a]); return e == nil && st.Size() >= int64(len(payload)) })
			}
			if err := joined.GetFocusedWindow().SendInput([]byte("!")); err != nil {
				t.Fatal(err)
			}
			rigWaitUntil(t, "new input in the peer selection", func() bool { st, e := os.Stat(paths[wantFocus]); return e == nil && st.Size() > 0 })
			for i, path := range paths {
				data, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				expected := ""
				if i == a && scenario != "expired" {
					expected = payload
				}
				if i == wantFocus {
					expected = "!"
				}
				if string(data) != expected {
					t.Errorf("reader %d got %q want %q", i, data, expected)
				}
			}
		})
	}
}

func TestMissingInputPTYReportsFailure(t *testing.T) {
	r := newRig(t, 1)
	refused := make(chan string, 1)
	r.client.OnPasteRefused(func(_, message string) { refused <- message })
	if err := r.client.WritePTY("00000000-0000-0000-0000-000000000000", []byte("x")); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-refused:
		if msg != session.InputPaneGone {
			t.Fatalf("unexpected message %q", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no warning for a missing PTY")
	}
}
