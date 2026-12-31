package session

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func evalRealDir(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

// TestRestartWindowPreservesOwnCwdAcrossTwoPanes proves that restart-window
// reads the restarted pane's own working directory before ending its process
// (including after a live cd and for live or ended agent panes), rather than
// opening in the focused pane's folder.
func TestRestartWindowPreservesOwnCwdAcrossTwoPanes(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	d, sp := startTestDaemon(t)
	d.manager.SetNewWindowInheritCwd(true)
	c := dialVerb(t, sp)

	root := t.TempDir()
	dirA := evalRealDir(t, filepath.Join(root, "alpha"))
	dirA2 := evalRealDir(t, filepath.Join(root, "alpha-moved"))
	dirB := evalRealDir(t, filepath.Join(root, "beta"))
	dirAgent := evalRealDir(t, filepath.Join(root, "agent-work"))

	res := result(t, callP(c, t, "new-session", map[string]any{"name": "work", "cwd": dirA}))
	_ = res
	sess := d.manager.GetSession("work")
	if sess == nil {
		t.Fatal("session work missing")
	}
	winA := sess.GetState().Windows[0].ID

	createdB := result(t, callP(c, t, "new-window", map[string]any{"session": "work", "name": "paneB", "cwd": dirB}))
	winB, _ := createdB["window_id"].(string)
	if winB == "" {
		t.Fatalf("new-window B returned %v", createdB)
	}
	result(t, callP(c, t, "focus-window", map[string]any{"session": "work", "window": winB}))

	waitPaneCwd := func(winID, want string) {
		t.Helper()
		eventually(t, "pane cwd "+want, 5*time.Second, func() bool {
			w, ok := findWindowState(sess.GetState(), winID)
			if !ok {
				return false
			}
			p := sess.GetPTY(w.PTYID)
			if p == nil {
				return false
			}
			got, ok := p.ProcessCwd()
			if !ok {
				return false
			}
			if real, err := filepath.EvalSymlinks(got); err == nil {
				got = real
			}
			return got == want
		})
	}

	waitPaneCwd(winA, dirA)
	waitPaneCwd(winB, dirB)

	beforeA, _ := findWindowState(sess.GetState(), winA)
	restarted := result(t, callP(c, t, "restart-window", map[string]any{"session": "work", "window": winA}))
	if restarted["window_id"] != winA {
		t.Fatalf("restart-window returned %v, want window_id %s", restarted, winA)
	}
	afterA, ok := findWindowState(sess.GetState(), winA)
	if !ok {
		t.Fatal("window A disappeared after restart")
	}
	if afterA.PTYID == beforeA.PTYID {
		t.Fatalf("window A kept old PTY %s", beforeA.PTYID)
	}
	waitPaneCwd(winA, dirA)
	waitPaneCwd(winB, dirB)

	result(t, callP(c, t, "send-text", map[string]any{"session": "work", "window": winA, "text": "cd " + dirA2 + "\n"}))
	waitPaneCwd(winA, dirA2)
	result(t, callP(c, t, "focus-window", map[string]any{"session": "work", "window": winB}))
	result(t, callP(c, t, "restart-window", map[string]any{"session": "work", "window": winA}))
	waitPaneCwd(winA, dirA2)

	createdAgent := result(t, callP(c, t, "new-window", map[string]any{"session": "work", "name": "agent", "cwd": dirAgent}))
	winAgent, _ := createdAgent["window_id"].(string)
	waitPaneCwd(winAgent, dirAgent)
	if err := sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, winAgent)
		if err != nil {
			return err
		}
		st.Windows[i].AgentHarness = "claude-code"
		st.Windows[i].AgentState = AgentStateWorking
		st.Windows[i].AgentSessionID = "conv-agent-restart"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sess.noteAgentStartDir(winAgent, "conv-agent-restart", dirAgent)
	result(t, callP(c, t, "focus-window", map[string]any{"session": "work", "window": winB}))
	result(t, callP(c, t, "restart-window", map[string]any{"session": "work", "window": winAgent}))
	waitPaneCwd(winAgent, dirAgent)
	afterAgent, _ := findWindowState(sess.GetState(), winAgent)
	if afterAgent.AgentState != AgentStateNone {
		t.Fatalf("restarted agent pane kept live agent state %v", afterAgent.AgentState)
	}

	createdEnded := result(t, callP(c, t, "new-window", map[string]any{
		"session":   "work",
		"name":      "ended-agent",
		"cwd":       dirAgent,
		"keep_open": true,
		"command":   []string{"/bin/sh", "-c", "exit 0"},
	}))
	winEnded, _ := createdEnded["window_id"].(string)
	eventually(t, "ended agent process exits", 5*time.Second, func() bool {
		w, ok := findWindowState(sess.GetState(), winEnded)
		if !ok {
			return false
		}
		p := sess.GetPTY(w.PTYID)
		return p != nil && p.IsExited()
	})
	if err := sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, winEnded)
		if err != nil {
			return err
		}
		st.Windows[i].AgentHarness = "claude-code"
		st.Windows[i].AgentSessionID = "conv-ended-restart"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sess.noteAgentStartDir(winEnded, "conv-ended-restart", dirAgent)
	result(t, callP(c, t, "focus-window", map[string]any{"session": "work", "window": winB}))
	result(t, callP(c, t, "restart-window", map[string]any{"session": "work", "window": winEnded}))
	waitPaneCwd(winEnded, dirAgent)
}

// TestRestartWindowAccessClassAndSetWindowRejectsRestart proves that set-window
// no longer accepts restart, that restart-window enforces the same admin access
// class as close-window, and that a restarted pane retains its existing grants.
func TestRestartWindowAccessClassAndSetWindowRejectsRestart(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	d, sp, a1, a2, _ := scopeFixture(t)
	setStrict(d)
	sess := d.manager.GetSession("a")

	person := dialVerb(t, sp)
	resp := callP(person, t, "set-window", map[string]any{"session": "a", "window": a2, "restart": true})
	if code := errCode(t, resp); code != ErrVerbInvalidParams {
		t.Fatalf("set-window with restart answered %q, want %q", code, ErrVerbInvalidParams)
	}

	readOnly := dialVerb(t, sp)
	result(t, callP(readOnly, t, "restrict-connection", map[string]any{"read_only": true}))
	wantForbidden(t, "restart-window under read_only", callP(readOnly, t, "restart-window", map[string]any{"session": "a", "window": a2}))

	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	d.manager.grants.set(a1, new(GrantRead|GrantWrite|GrantFan|GrantRespond))
	d.settle()
	paneConn := dialVerb(t, sp)
	wantForbidden(t, "restart-window from non-admin pane", callP(paneConn, t, "restart-window", map[string]any{"session": "a", "window": a2}))

	d.manager.grants.set(a2, new(GrantRead))
	d.settle()
	before, _ := findWindowState(sess.GetState(), a2)

	d.manager.grants.set(a1, new(GrantAdmin))
	d.settle()
	result(t, callP(paneConn, t, "restart-window", map[string]any{"session": "a", "window": a2}))
	after, ok := findWindowState(sess.GetState(), a2)
	if !ok || after.PTYID == before.PTYID {
		t.Fatalf("admin restart-window failed: ok=%v before=%s after=%s", ok, before.PTYID, after.PTYID)
	}
	if held, explicit := d.manager.grants.effective(a2); held != GrantRead || !explicit {
		t.Fatalf("restarted pane grants = (%v, %v), want (read, true)", held, explicit)
	}
}

// TestRestartWindowLateOldExitAndAttachedClientShowsNewShell proves that a late
// exit callback from the old PTY does not close the restarted window, and that
// both an attached TUIClient and a stream-pane client see the new shell.
func TestRestartWindowLateOldExitAndAttachedClientShowsNewShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "live")
	winID := sess.GetState().Windows[0].ID
	oldPTYID := sess.GetState().Windows[0].PTYID

	tui := NewTUIClient()
	if err := tui.Connect("test", 80, 24); err != nil {
		t.Fatalf("TUIClient connect: %v", err)
	}
	t.Cleanup(func() { _ = tui.Close() })
	if _, err := tui.AttachSession("live", false, 80, 24); err != nil {
		t.Fatalf("TUIClient attach: %v", err)
	}

	var oldClosed atomic.Bool
	tui.OnPTYClosed(oldPTYID, func() {
		oldClosed.Store(true)
	})

	var syncMu sync.Mutex
	var syncedPTYID string
	tui.OnStateSync(func(st *SessionState, _, _ string) {
		if st == nil {
			return
		}
		if w, ok := findWindowState(st, winID); ok {
			syncMu.Lock()
			syncedPTYID = w.PTYID
			syncMu.Unlock()
		}
	})
	tui.StartReadLoop()

	streamConn := dialVerb(t, sp)
	streamClient := dc.New(streamConn.conn, streamConn.r)
	if err := streamClient.Hello("test"); err != nil {
		t.Fatalf("streamClient Hello: %v", err)
	}
	ps, _, err := streamClient.OpenPaneStream(map[string]any{"session": "live", "window": winID})
	if err != nil {
		t.Fatalf("OpenPaneStream: %v", err)
	}
	t.Cleanup(func() { _ = ps.Close() })

	var streamMu sync.Mutex
	var streamBuf bytes.Buffer
	streamEnded := make(chan error, 1)
	go func() {
		for {
			kind, payload, rerr := ps.ReadFrame()
			if rerr != nil {
				streamEnded <- rerr
				return
			}
			if kind == PaneFrameOutput && len(payload) > 8 {
				streamMu.Lock()
				_, _ = streamBuf.Write(payload[8:])
				streamMu.Unlock()
			} else if kind == PaneFrameSnapshot && len(payload) > 12 {
				streamMu.Lock()
				_, _ = streamBuf.Write(payload[12:])
				streamMu.Unlock()
			}
		}
	}()

	oldPTY := sess.GetPTY(oldPTYID)
	oldOnExit := oldPTY.onExit

	vc := dialVerb(t, sp)
	result(t, callP(vc, t, "restart-window", map[string]any{"session": "live", "window": winID}))

	var lateWG sync.WaitGroup
	lateWG.Add(2)
	go func() {
		defer lateWG.Done()
		if oldOnExit != nil {
			oldOnExit(oldPTYID)
		}
		d.notifyPTYClosed(sess.ID, oldPTYID)
	}()
	go func() {
		defer lateWG.Done()
		d.closeWindowOfPTY(sess, oldPTYID, false)
	}()
	lateWG.Wait()

	var newPTYID string
	eventually(t, "TUIClient receives new PTYID in state sync", 5*time.Second, func() bool {
		syncMu.Lock()
		defer syncMu.Unlock()
		if syncedPTYID != "" && syncedPTYID != oldPTYID {
			newPTYID = syncedPTYID
			return true
		}
		return false
	})

	if oldClosed.Load() {
		t.Fatal("late exit of old PTY fired OnPTYClosed on attached TUIClient")
	}
	if w, ok := findWindowState(sess.GetState(), winID); !ok || w.PTYID != newPTYID {
		t.Fatalf("window missing or wrong PTY after restart: ok=%v got=%s want=%s", ok, w.PTYID, newPTYID)
	}

	var tuiOutMu sync.Mutex
	var tuiOut bytes.Buffer
	if err := tui.SubscribePTY(newPTYID, 0, false, func(data []byte) {
		tuiOutMu.Lock()
		_, _ = tuiOut.Write(data)
		tuiOutMu.Unlock()
	}); err != nil {
		t.Fatalf("SubscribePTY new shell: %v", err)
	}
	if err := tui.WritePTY(newPTYID, []byte("echo NEW_SHELL_ALIVE_OK\n")); err != nil {
		t.Fatalf("WritePTY new shell: %v", err)
	}

	eventually(t, "attached TUIClient sees new shell output", 5*time.Second, func() bool {
		tuiOutMu.Lock()
		defer tuiOutMu.Unlock()
		return strings.Contains(tuiOut.String(), "NEW_SHELL_ALIVE_OK")
	})
	eventually(t, "attached stream-pane sees new shell output without closing", 5*time.Second, func() bool {
		select {
		case rerr := <-streamEnded:
			t.Fatalf("stream-pane closed during restart: %v", rerr)
		default:
		}
		streamMu.Lock()
		defer streamMu.Unlock()
		return strings.Contains(streamBuf.String(), "NEW_SHELL_ALIVE_OK")
	})
	if oldClosed.Load() {
		t.Fatal("late exit of old PTY fired OnPTYClosed after new shell ran")
	}
}
