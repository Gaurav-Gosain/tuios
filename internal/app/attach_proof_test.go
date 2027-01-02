package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/tape"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

type attachProxy struct {
	ln       net.Listener
	target   string
	halfRTT  time.Duration
	rewrite  func(fromDaemon bool, msg *session.Message) *session.Message
	mu       sync.Mutex
	conns    []net.Conn
	stopOnce sync.Once
}

func startAttachProxy(tb testing.TB, listenPath, targetPath string, halfRTT time.Duration, rewrite func(bool, *session.Message) *session.Message) *attachProxy {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(listenPath), 0o700); err != nil {
		tb.Fatalf("mkdir proxy dir: %v", err)
	}
	_ = os.Remove(listenPath)
	ln, err := net.Listen("unix", listenPath)
	if err != nil {
		tb.Fatalf("listen proxy %s: %v", listenPath, err)
	}
	p := &attachProxy{ln: ln, target: targetPath, halfRTT: halfRTT, rewrite: rewrite}
	tb.Cleanup(p.Close)
	go p.acceptLoop()
	return p
}

func (p *attachProxy) Close() {
	p.stopOnce.Do(func() {
		_ = p.ln.Close()
		p.DropConnections()
	})
}

func (p *attachProxy) DropConnections() {
	p.mu.Lock()
	conns := p.conns
	p.conns = nil
	p.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (p *attachProxy) track(c net.Conn) {
	p.mu.Lock()
	p.conns = append(p.conns, c)
	p.mu.Unlock()
}

func (p *attachProxy) acceptLoop() {
	for {
		clientConn, err := p.ln.Accept()
		if err != nil {
			return
		}
		daemonConn, err := net.Dial("unix", p.target)
		if err != nil {
			_ = clientConn.Close()
			continue
		}
		p.track(clientConn)
		p.track(daemonConn)
		go p.pipe(clientConn, daemonConn, false)
		go p.pipe(daemonConn, clientConn, true)
	}
}

func (p *attachProxy) pipe(src, dst net.Conn, fromDaemon bool) {
	defer func() {
		_ = src.Close()
		_ = dst.Close()
	}()
	if p.rewrite == nil && p.halfRTT == 0 {
		_, _ = io.Copy(dst, src)
		return
	}
	type queued struct {
		msg *session.Message
		at  time.Time
	}
	ch := make(chan queued, 256)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for item := range ch {
			if wait := time.Until(item.at); wait > 0 {
				time.Sleep(wait)
			}
			if err := session.WriteMessage(dst, item.msg); err != nil {
				_ = src.Close()
				return
			}
		}
	}()
	for {
		msg, err := session.ReadMessage(src)
		if err != nil {
			close(ch)
			<-done
			return
		}
		if p.rewrite != nil {
			msg = p.rewrite(fromDaemon, msg)
		}
		select {
		case ch <- queued{msg: msg, at: time.Now().Add(p.halfRTT)}:
		case <-done:
			return
		}
	}
}

func setupAttachPanesDaemonOnSocket(tb testing.TB, sockPath string, nPanes, workspaces int) (d *session.Daemon, name string, cols, rows int, markers []string) {
	tb.Helper()
	origLog := log.Writer()
	log.SetOutput(io.Discard)
	tb.Cleanup(func() { log.SetOutput(origLog) })
	tb.Setenv("SHELL", rigShell())
	tb.Setenv("PS1", "$ ")

	d = session.NewDaemon(&session.DaemonConfig{
		Version:            "test",
		DisableAutoRestore: true,
		WindowSize:         config.WindowSizeSmallest,
		SocketPath:         sockPath,
	})
	if err := d.Start(); err != nil {
		tb.Fatalf("daemon start: %v", err)
	}
	tb.Cleanup(d.Stop)

	cols, rows = 122, 42
	name = fmt.Sprintf("proof%d-ws%d", nPanes, workspaces)

	bootDir := testutil.RuntimeDir(tb)
	tb.Setenv("XDG_RUNTIME_DIR", bootDir)
	realSockLink := filepath.Join(bootDir, "tuios", "tuios.sock")
	if err := os.MkdirAll(filepath.Dir(realSockLink), 0o700); err != nil {
		tb.Fatalf("mkdir boot dir: %v", err)
	}
	if err := os.Symlink(sockPath, realSockLink); err != nil {
		tb.Fatalf("symlink sock: %v", err)
	}

	boot := session.NewTUIClient()
	if err := boot.Connect("test", cols, rows); err != nil {
		tb.Fatalf("bootstrap connect: %v", err)
	}
	if err := boot.CreateDetachedSession(name, cols, rows); err != nil {
		tb.Fatalf("create session: %v", err)
	}
	if _, err := boot.AttachSession(name, false, cols, rows); err != nil {
		tb.Fatalf("bootstrap attach: %v", err)
	}
	boot.StartReadLoop()
	for range nPanes - 1 {
		if err := boot.SendIntent("NewWindow"); err != nil {
			tb.Fatalf("new window: %v", err)
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		list, err := boot.RefreshSessionList()
		if err == nil {
			for _, s := range list {
				if s.Name == name && s.WindowCount == nPanes {
					goto windowsReady
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	tb.Fatalf("timed out waiting for %d windows", nPanes)
windowsReady:
	_ = boot.Detach()
	_ = boot.Close()

	ctl := session.NewTUIClient()
	if err := ctl.Connect("test", cols, rows); err != nil {
		tb.Fatalf("ctl connect: %v", err)
	}
	sessState, err := ctl.AttachSession(name, false, cols, rows)
	if err != nil {
		tb.Fatalf("ctl attach: %v", err)
	}
	ctl.StartReadLoop()
	if workspaces > 1 {
		for i := range sessState.Windows {
			sessState.Windows[i].Workspace = 1 + (i % workspaces)
		}
		sessState.CurrentWorkspace = 1
		if len(sessState.Windows) > 0 {
			sessState.FocusedWindowID = sessState.Windows[0].ID
		}
		if err := ctl.UpdateState(sessState); err != nil {
			tb.Fatalf("update state workspaces: %v", err)
		}
	}
	cfg := config.DefaultConfig()
	kb := config.NewKeybindRegistry(cfg)
	setupOS := NewOS(OSOptions{
		UserConfig:      cfg,
		KeybindRegistry: kb,
		Width:           cols,
		Height:          rows,
		IsDaemonSession: true,
		DaemonClient:    ctl,
		SessionName:     name,
	})
	if err := setupOS.RestoreFromState(sessState); err != nil {
		tb.Fatalf("setup RestoreFromState: %v", err)
	}
	if err := setupOS.SetupPTYOutputHandlers(); err != nil {
		tb.Fatalf("setup SetupPTYOutputHandlers: %v", err)
	}
	for ws := 1; ws <= workspaces; ws++ {
		if ws != setupOS.CurrentWorkspace {
			setupOS.SwitchToWorkspace(ws)
		}
		if setupOS.AutoTiling {
			setupOS.TileAllWindows()
		}
	}
	if setupOS.CurrentWorkspace != 1 {
		setupOS.SwitchToWorkspace(1)
	}
	setupOS.SyncDaemonPTYDimensions()
	setupOS.SyncStateToDaemon()
	for _, w := range setupOS.Windows {
		w.Close()
	}
	setupOS.DaemonClient = nil
	setupOS.Cleanup()
	time.Sleep(100 * time.Millisecond)

	baseHistory := feelAppHistoryBytes(vt.DefaultScrollbackSize + 100)
	markers = make([]string, len(sessState.Windows))
	for i, w := range sessState.Windows {
		marker := fmt.Sprintf("PANE_PROOF_MARKER_%02d", i)
		markers[i] = marker
		payloadPath := filepath.Join(tb.TempDir(), fmt.Sprintf("pane_%02d.txt", i))
		payload := append(append([]byte(nil), baseHistory...), []byte(marker+"\r\n")...)
		if err := os.WriteFile(payloadPath, payload, 0o600); err != nil {
			tb.Fatalf("write payload %d: %v", i, err)
		}
		if err := ctl.WritePTY(w.PTYID, []byte(fmt.Sprintf("cat %q\n", payloadPath))); err != nil {
			tb.Fatalf("write pty %d: %v", i, err)
		}
	}
	deadline = time.Now().Add(40 * time.Second)
	for i, w := range sessState.Windows {
		for {
			st, err := ctl.GetTerminalState(w.PTYID, -1, 0)
			if err == nil && st != nil && st.ScrollbackLen >= 5000 {
				if err := st.Unpack(); err == nil {
					var sb strings.Builder
					for _, row := range st.Screen {
						for _, c := range row {
							sb.WriteString(c.Content)
						}
					}
					if strings.Contains(sb.String(), markers[i]) {
						break
					}
				}
			}
			if time.Now().After(deadline) {
				tb.Fatalf("timed out filling pane %d (%s)", i, w.PTYID)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	_ = ctl.Detach()
	_ = ctl.Close()
	return d, name, cols, rows, markers
}

func attachTestClient(tb testing.TB, name string, cols, rows int, snapshotScrollback int) (*OS, *session.TUIClient) {
	tb.Helper()
	cfg := config.DefaultConfig()
	kb := config.NewKeybindRegistry(cfg)
	client := session.NewTUIClient()
	if err := client.Connect("test", cols, rows); err != nil {
		tb.Fatalf("connect: %v", err)
	}
	state, err := client.AttachSession(name, false, cols, rows)
	if err != nil {
		_ = client.Close()
		tb.Fatalf("attach: %v", err)
	}
	client.StartReadLoop()
	m := NewOS(OSOptions{
		UserConfig:      cfg,
		KeybindRegistry: kb,
		Width:           cols,
		Height:          rows,
		IsDaemonSession: true,
		DaemonClient:    client,
		SessionName:     name,
	})
	m.SnapshotScrollback = snapshotScrollback
	if err := m.RestoreFromState(state); err != nil {
		_ = client.Close()
		tb.Fatalf("RestoreFromState: %v", err)
	}
	if err := m.RestoreTerminalStates(); err != nil {
		_ = client.Close()
		tb.Fatalf("RestoreTerminalStates: %v", err)
	}
	if err := m.SetupPTYOutputHandlers(); err != nil {
		_ = client.Close()
		tb.Fatalf("SetupPTYOutputHandlers: %v", err)
	}
	return m, client
}

func resetWorkspaceOne(tb testing.TB, name string, cols, rows int) {
	tb.Helper()
	client := session.NewTUIClient()
	if err := client.Connect("test", cols, rows); err != nil {
		tb.Fatalf("reset connect: %v", err)
	}
	defer func() {
		_ = client.Detach()
		_ = client.Close()
	}()
	state, err := client.AttachSession(name, false, cols, rows)
	if err != nil {
		tb.Fatalf("reset attach: %v", err)
	}
	client.StartReadLoop()
	state.CurrentWorkspace = 1
	for _, w := range state.Windows {
		if w.Workspace == 1 {
			state.FocusedWindowID = w.ID
			break
		}
	}
	if err := client.UpdateState(state); err != nil {
		tb.Fatalf("reset UpdateState: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		list, err := client.RefreshSessionList()
		if err == nil {
			for _, s := range list {
				if s.Name == name && s.CurrentWorkspace == 1 {
					return
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	tb.Fatalf("timed out waiting for session %q to reset to workspace 1", name)
}

func closeTestClient(m *OS, client *session.TUIClient) {
	for _, w := range m.Windows {
		w.Close()
	}
	m.Cleanup()
	_ = client.Detach()
	_ = client.Close()
}

func readRemoteRowText(w *terminal.Window, row int) (string, bool) {
	w.RLockIO()
	defer w.RUnlockIO()
	line := w.ScrollbackLine(row)
	if line == nil {
		return "", false
	}
	var sb strings.Builder
	for _, c := range line {
		sb.WriteString(c.Content)
	}
	return strings.TrimSpace(sb.String()), true
}

func readFullHistorySample(t *testing.T, w *terminal.Window) (sbLen int, oldest, newest string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var err error
		if sbLen, oldest, newest, err = tryHistorySample(t, w); err == nil {
			return sbLen, oldest, newest
		}
		if !errors.Is(err, terminal.ErrHistoryGone) || time.Now().After(deadline) {
			t.Fatalf("pane %s ReadHistory failed: %v", w.ID, err)
		}
	}
}

func tryHistorySample(t *testing.T, w *terminal.Window) (sbLen int, oldest, newest string, err error) {
	t.Helper()
	w.RLockIO()
	sbLen = w.ScrollbackLen()
	hrOld := w.ReadHistory(0, 1)
	hrNew := w.ReadHistory(sbLen-1, sbLen)
	w.RUnlockIO()
	if sbLen < 5000 {
		return sbLen, "", "", fmt.Errorf("%w: %d lines, want >= 5000", terminal.ErrHistoryGone, sbLen)
	}
	readOne := func(hr *terminal.HistoryRead, idx int) (string, error) {
		if hr == nil {
			txt, ok := readRemoteRowText(w, idx)
			if !ok {
				t.Fatalf("pane %s local row %d missing", w.ID, idx)
			}
			return txt, nil
		}
		var out string
		err := hr.Rows(context.Background(), func(_ int, line uv.Line, _, _ bool) {
			var sb strings.Builder
			for _, c := range line {
				sb.WriteString(c.Content)
			}
			out = strings.TrimSpace(sb.String())
		})
		return out, err
	}
	if oldest, err = readOne(hrOld, 0); err == nil {
		newest, err = readOne(hrNew, sbLen-1)
	}
	return sbLen, oldest, newest, err
}

func TestAttachHiddenPaneReadersNeverEmpty(t *testing.T) {
	sockPath := filepath.Join(testutil.RuntimeDir(t), "real.sock")
	_, name, cols, rows, markers := setupAttachPanesDaemonOnSocket(t, sockPath, 6, 3)

	t.Run("navigator-overview-and-search", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		nav := m.navigatorCurrentSession()
		if len(nav.Panes) != 6 {
			t.Fatalf("nav panes = %d, want 6", len(nav.Panes))
		}
		for i, p := range nav.Panes {
			joined := strings.Join(p.Text, "\n")
			if !strings.Contains(joined, markers[i]) {
				t.Fatalf("navigator pane %d (ws %d) missing %q in Text: %q", i, p.Workspace, markers[i], joined)
			}
		}
	})

	t.Run("navigator-screen-preview-and-grid", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		hiddenIdx := -1
		for i, w := range m.Windows {
			if w.Workspace == 2 {
				hiddenIdx = i
				break
			}
		}
		w := m.Windows[hiddenIdx]
		s := navSession{Current: true}
		p := navPane{ID: w.ID}
		lines := m.navigatorScreen(&s, &p, 80, 20)
		joined := strings.Join(lines, "\n")
		if !strings.Contains(joined, markers[hiddenIdx]) {
			t.Fatalf("navigatorScreen for hidden pane %d missing %q", hiddenIdx, markers[hiddenIdx])
		}
	})

	t.Run("cockpit-live-preview", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		hiddenIdx := -1
		for i, w := range m.Windows {
			if w.Workspace == 3 {
				hiddenIdx = i
				break
			}
		}
		w := m.Windows[hiddenIdx]
		m.Inbox.ck.liveID = w.ID
		m.Inbox.ck.liveDirty = true
		body, ok := m.cockpitLiveBody(sidebarAgentEntry{WindowID: w.ID}, 80, 20)
		if !ok || !strings.Contains(body, markers[hiddenIdx]) {
			t.Fatalf("cockpitLiveBody for hidden pane %d ok=%v missing %q", hiddenIdx, ok, markers[hiddenIdx])
		}
	})

	t.Run("pip-preview", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		m.ensurePanePrimeChan()
		hiddenIdx := -1
		for i, w := range m.Windows {
			if w.Workspace == 2 {
				hiddenIdx = i
				break
			}
		}
		w := m.Windows[hiddenIdx]
		if err := m.PinPiP(w.ID); err != nil {
			t.Fatalf("PinPiP: %v", err)
		}
		if !screenContainsText(w, markers[hiddenIdx]) {
			t.Fatalf("PinPiP hidden pane %d empty before async prime landed", hiddenIdx)
		}
	})

	t.Run("screenshot-hidden-window", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		hiddenIdx := -1
		for i, w := range m.Windows {
			if w.Workspace == 3 {
				hiddenIdx = i
				break
			}
		}
		grid, _ := m.windowShot(m.Windows[hiddenIdx], m.shotPalette(), false)
		if grid == nil {
			t.Fatal("windowShot returned nil grid")
		}
		var sb strings.Builder
		for _, row := range grid.Cells {
			for _, c := range row {
				sb.WriteString(c.Cluster)
			}
		}
		if !strings.Contains(sb.String(), markers[hiddenIdx]) {
			t.Fatalf("windowShot for hidden pane %d missing %q", hiddenIdx, markers[hiddenIdx])
		}
	})

	t.Run("tape-window-list-and-condition", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		hiddenIdx := -1
		for i, w := range m.Windows {
			if w.Workspace == 2 {
				hiddenIdx = i
				break
			}
		}
		w := m.Windows[hiddenIdx]
		w.CustomName = "hidden-target"
		cond := tape.Condition{
			Kind:    "text",
			Pane:    "hidden-target",
			Pattern: regexp.MustCompile(markers[hiddenIdx]),
		}
		if err := m.CheckCondition(cond); err != nil {
			t.Fatalf("CheckCondition on hidden pane failed: %v", err)
		}

		m2, client2 := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m2, client2)
		data := m2.GetWindowListData()
		wins, _ := data["windows"].([]map[string]any)
		if len(wins) != 6 {
			t.Fatalf("GetWindowListData windows = %d, want 6", len(wins))
		}
		for i, info := range wins {
			sbLen, _ := info["scrollback_lines"].(int)
			if sbLen < 5000 {
				t.Fatalf("window %d scrollback_lines = %d, want >= 5000", i, sbLen)
			}
		}
	})

	t.Run("hidden-screens-without-subscribing", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		for i, w := range m.Windows {
			if !screenContainsText(w, markers[i]) {
				t.Fatalf("pane %d (ws %d) missing %q", i, w.Workspace, markers[i])
			}
			if w.Workspace != 1 && m.SubscribedPTYs[w.PTYID] {
				t.Fatalf("hidden pane %d subscribed", i)
			}
		}
	})
}

func TestAttachDropAndLiveUpgradeRightAfterAttach(t *testing.T) {
	realSock := filepath.Join(testutil.RuntimeDir(t), "real-drop.sock")
	_, name, cols, rows, markers := setupAttachPanesDaemonOnSocket(t, realSock, 6, 3)

	proxyDir := testutil.RuntimeDir(t)
	proxySock := filepath.Join(proxyDir, "tuios", "tuios.sock")
	proxy := startAttachProxy(t, proxySock, realSock, 0, nil)
	t.Setenv("XDG_RUNTIME_DIR", proxyDir)

	t.Run("link-drop-resume-on-host-same-panes", func(t *testing.T) {
		m, client := attachTestClient(t, name, cols, rows, 0)
		m.AttachedHost = "box"
		m.hostReconnect = &hostReconnect{host: "box", since: time.Now()}
		proxy.DropConnections()
		_ = client.Close()

		next := session.NewTUIClient()
		if err := next.Connect("test", cols, rows); err != nil {
			t.Fatalf("reconnect dial: %v", err)
		}
		state, err := next.AttachSession(name, false, cols, rows)
		if err != nil {
			_ = next.Close()
			t.Fatalf("reconnect attach: %v", err)
		}
		_ = m.resumeOnHost(next, state)
		defer closeTestClient(m, next)

		for i, w := range m.Windows {
			if w.Workspace != 1 {
				_, oldest, _ := readFullHistorySample(t, w)
				if oldest == "" {
					t.Errorf("hidden pane %d lost history on reconnect", i)
				}
				continue
			}
			if !screenContainsText(w, markers[i]) {
				t.Fatalf("ws1 pane %d missing marker after link drop", i)
			}
			_, oldest, newest := readFullHistorySample(t, w)
			if oldest == "" || newest == "" {
				t.Fatalf("ws1 pane %d empty history after link drop", i)
			}
		}
		m.SwitchToWorkspace(2)
		for i, w := range m.Windows {
			if w.Workspace == 2 {
				if !screenContainsText(w, markers[i]) {
					t.Fatalf("ws2 pane %d missing marker after link drop + switch", i)
				}
				_, oldest, newest := readFullHistorySample(t, w)
				if oldest == "" || newest == "" {
					t.Fatalf("ws2 pane %d empty history after link drop + switch", i)
				}
			}
		}
		m.SwitchToWorkspace(3)
		for i, w := range m.Windows {
			if w.Workspace == 3 {
				if !screenContainsText(w, markers[i]) {
					t.Fatalf("ws3 pane %d missing marker after link drop + switch", i)
				}
				_, oldest, newest := readFullHistorySample(t, w)
				if oldest == "" || newest == "" {
					t.Fatalf("ws3 pane %d empty history after link drop + switch", i)
				}
			}
		}
	})

	t.Run("live-daemon-upgrade-resume-on-new-daemon", func(t *testing.T) {
		resetWorkspaceOne(t, name, cols, rows)
		m, client := attachTestClient(t, name, cols, rows, 0)
		proxy.DropConnections()
		_ = client.Close()

		next := session.NewTUIClient()
		if err := next.Connect("test-next", cols, rows); err != nil {
			t.Fatalf("upgrade reconnect dial: %v", err)
		}
		state, err := next.AttachSession(name, false, cols, rows)
		if err != nil {
			_ = next.Close()
			t.Fatalf("upgrade reconnect attach: %v", err)
		}
		m.daemonReconnect = &daemonReconnect{gen: 1, sessionName: name, since: time.Now()}
		_ = m.resumeOnNewDaemon(next, state, nil)
		defer closeTestClient(m, next)

		for ws := 1; ws <= 3; ws++ {
			if ws != m.CurrentWorkspace {
				m.SwitchToWorkspace(ws)
			}
			for i, w := range m.Windows {
				if w.Workspace != ws {
					continue
				}
				if !screenContainsText(w, markers[i]) {
					t.Fatalf("ws%d pane %d missing marker after live upgrade reconnect", ws, i)
				}
				_, oldest, newest := readFullHistorySample(t, w)
				if oldest == "" || newest == "" {
					t.Fatalf("ws%d pane %d empty history after live upgrade reconnect", ws, i)
				}
			}
		}
	})
}

func TestAttachMixedVintagesV0140(t *testing.T) {
	realSock := filepath.Join(testutil.RuntimeDir(t), "real-v0140.sock")
	_, name, cols, rows, markers := setupAttachPanesDaemonOnSocket(t, realSock, 6, 3)

	v0140Features := []string{
		string(session.FeatureRemoteHistory),
		string(session.FeaturePTYFrames),
		string(session.FeaturePTYFrameAcks),
		string(session.FeatureGraphicsHold),
		string(session.FeatureClientAway),
		string(session.FeaturePasteFrames),
	}

	t.Run("v0140-daemon-with-new-client", func(t *testing.T) {
		dir := testutil.RuntimeDir(t)
		sock := filepath.Join(dir, "tuios", "tuios.sock")
		rewrite := func(fromDaemon bool, msg *session.Message) *session.Message {
			if fromDaemon && msg.Type == session.MsgWelcome {
				var w session.WelcomePayload
				if err := msg.ParsePayload(&w); err == nil {
					w.Version = "v0.14.0"
					w.Features = slices.Clone(v0140Features)
					if out, err := session.NewMessage(session.MsgWelcome, &w); err == nil {
						out.ReqID = msg.ReqID
						return out
					}
				}
			}
			if !fromDaemon && msg.Type == session.MsgGetTerminalState {
				var p session.GetTerminalStatePayload
				if err := msg.ParsePayload(&p); err == nil && p.HaveEnd != 0 {
					p.HaveEnd = 0
					if out, err := session.NewMessage(session.MsgGetTerminalState, &p); err == nil {
						out.ReqID = msg.ReqID
						return out
					}
				}
			}
			return msg
		}
		startAttachProxy(t, sock, realSock, 0, rewrite)
		t.Setenv("XDG_RUNTIME_DIR", dir)

		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		if client.DaemonVersion() != "v0.14.0" {
			t.Fatalf("DaemonVersion = %q, want v0.14.0", client.DaemonVersion())
		}

		for ws := 1; ws <= 3; ws++ {
			if ws != m.CurrentWorkspace {
				m.SwitchToWorkspace(ws)
			}
			for i, w := range m.Windows {
				if w.Workspace != ws {
					continue
				}
				if !screenContainsText(w, markers[i]) {
					t.Fatalf("ws%d pane %d missing marker against v0.14.0 daemon", ws, i)
				}
				_, oldest, newest := readFullHistorySample(t, w)
				if oldest == "" || newest == "" {
					t.Fatalf("ws%d pane %d missing history against v0.14.0 daemon", ws, i)
				}
			}
		}
	})

	t.Run("new-daemon-with-v0140-client", func(t *testing.T) {
		conn, err := net.Dial("unix", realSock)
		if err != nil {
			t.Fatalf("dial daemon: %v", err)
		}
		defer func() { _ = conn.Close() }()

		send := func(msgType session.MessageType, payload any, reqID uint64) {
			msg, err := session.NewMessage(msgType, payload)
			if err != nil {
				t.Fatalf("NewMessage(%v): %v", msgType, err)
			}
			msg.ReqID = reqID
			if err := session.WriteMessage(conn, msg); err != nil {
				t.Fatalf("WriteMessage(%v): %v", msgType, err)
			}
		}
		recvType := func(want session.MessageType) *session.Message {
			for {
				msg, err := session.ReadMessage(conn)
				if err != nil {
					t.Fatalf("ReadMessage waiting for %v: %v", want, err)
				}
				if msg.Type == want {
					return msg
				}
			}
		}

		send(session.MsgHello, &session.HelloPayload{
			Version:  "v0.14.0",
			Protocol: 3,
			Width:    cols,
			Height:   rows,
			Features: slices.Clone(v0140Features),
		}, 1)
		recvType(session.MsgWelcome)

		send(session.MsgAttach, &session.AttachPayload{
			SessionName: name,
			Width:       cols,
			Height:      rows,
		}, 2)
		attMsg := recvType(session.MsgAttached)
		var att session.AttachedPayload
		if err := attMsg.ParsePayload(&att); err != nil {
			t.Fatalf("parse Attached: %v", err)
		}
		if att.State == nil || len(att.State.Windows) != 6 {
			t.Fatalf("attached windows = %v, want 6", att.State)
		}

		ptyID := att.State.Windows[0].PTYID
		send(session.MsgGetTerminalState, &session.GetTerminalStatePayload{
			PTYID:              ptyID,
			IncludeScrollback:  true,
			MaxScrollbackLines: 0,
			Packed:             true,
		}, 3)
		stMsg := recvType(session.MsgTerminalState)
		var st session.TerminalStatePayload
		if err := stMsg.ParsePayload(&st); err != nil {
			t.Fatalf("parse TerminalState: %v", err)
		}
		if st.State == nil {
			t.Fatal("missing terminal state")
		}
		if st.State.ScrollbackLen < 5000 || len(st.State.PackedScrollback) == 0 {
			t.Fatalf("v0.14.0 client GetTerminalState returned incomplete scrollback: len=%d packed=%d",
				st.State.ScrollbackLen, len(st.State.PackedScrollback))
		}

		send(session.MsgReadHistory, &session.ReadHistoryPayload{
			PTYID:  ptyID,
			Before: st.State.ScrollbackBase + int64(st.State.ScrollbackLen),
			Max:    256,
		}, 4)
		hpMsg := recvType(session.MsgHistoryPage)
		var hp session.HistoryPagePayload
		if err := hpMsg.ParsePayload(&hp); err != nil {
			t.Fatalf("parse HistoryPage: %v", err)
		}
		if hp.Page == nil {
			t.Fatal("missing history page")
		}
		if hp.Page.Len() != 256 {
			t.Fatalf("v0.14.0 client ReadHistory page len = %v, want 256", hp.Page)
		}
	})

	t.Run("pre-remote-history-daemon-fallback", func(t *testing.T) {
		dir := testutil.RuntimeDir(t)
		sock := filepath.Join(dir, "tuios", "tuios.sock")
		rewrite := func(fromDaemon bool, msg *session.Message) *session.Message {
			if fromDaemon && msg.Type == session.MsgWelcome {
				var w session.WelcomePayload
				if err := msg.ParsePayload(&w); err == nil {
					w.Version = "v0.13.3"
					w.Features = nil
					if out, err := session.NewMessage(session.MsgWelcome, &w); err == nil {
						out.ReqID = msg.ReqID
						return out
					}
				}
			}
			return msg
		}
		startAttachProxy(t, sock, realSock, 0, rewrite)
		t.Setenv("XDG_RUNTIME_DIR", dir)

		resetWorkspaceOne(t, name, cols, rows)
		m, client := attachTestClient(t, name, cols, rows, 0)
		defer closeTestClient(m, client)
		if client.HasFeature(session.FeatureRemoteHistory) {
			t.Fatal("expected FeatureRemoteHistory to be absent")
		}
		for i, w := range m.Windows {
			if w.Workspace == 1 {
				if !screenContainsText(w, markers[i]) {
					t.Fatalf("ws1 pane %d missing marker in fallback mode", i)
				}
				w.RLockIO()
				localSB := w.Terminal.ScrollbackLen()
				w.RUnlockIO()
				if localSB < 1000 {
					t.Fatalf("ws1 pane %d local scrollback = %d, want >= 1000 in fallback mode", i, localSB)
				}
			}
		}
	})
}
