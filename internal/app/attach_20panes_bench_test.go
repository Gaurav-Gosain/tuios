package app

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

func setupAttachPanesDaemon(tb testing.TB, nPanes, workspaces int) (name string, cols, rows int) {
	tb.Helper()
	origLog := log.Writer()
	log.SetOutput(io.Discard)
	tb.Cleanup(func() { log.SetOutput(origLog) })
	tb.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(tb))
	tb.Setenv("SHELL", rigShell())
	tb.Setenv("PS1", "$ ")

	payloadPath := filepath.Join(tb.TempDir(), "pane_payload.txt")
	payload := append(feelAppHistoryBytes(vt.DefaultScrollbackSize+100), []byte("ATTACH20_READY\r\n")...)
	if err := os.WriteFile(payloadPath, payload, 0o600); err != nil {
		tb.Fatalf("write payload: %v", err)
	}

	d := session.NewDaemon(&session.DaemonConfig{
		Version:            "test",
		DisableAutoRestore: true,
		WindowSize:         config.WindowSizeSmallest,
	})
	if err := d.Start(); err != nil {
		tb.Fatalf("daemon start: %v", err)
	}
	tb.Cleanup(d.Stop)

	cols, rows = 122, 42
	name = fmt.Sprintf("attach%d-ws%d", nPanes, workspaces)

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
		sessState.FocusedWindowID = sessState.Windows[0].ID
		if err := ctl.UpdateState(sessState); err != nil {
			tb.Fatalf("update state workspaces: %v", err)
		}
	}
	cmdBytes := []byte(fmt.Sprintf("cat %q\n", payloadPath))
	for _, w := range sessState.Windows {
		if err := ctl.WritePTY(w.PTYID, cmdBytes); err != nil {
			tb.Fatalf("write pty: %v", err)
		}
	}
	deadline = time.Now().Add(40 * time.Second)
	for _, w := range sessState.Windows {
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
					if strings.Contains(sb.String(), "ATTACH20_READY") {
						break
					}
				}
			}
			if time.Now().After(deadline) {
				tb.Fatalf("timed out filling pane %s", w.PTYID)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	_ = ctl.Detach()
	_ = ctl.Close()
	return name, cols, rows
}

func setupAttach20PanesDaemon(b *testing.B, workspaces int) (name string, cols, rows int) {
	b.Helper()
	return setupAttachPanesDaemon(b, 20, workspaces)
}

func screenContainsText(w *terminal.Window, needle string) bool {
	w.RLockIO()
	defer w.RUnlockIO()
	var sb strings.Builder
	for y := range w.Terminal.Height() {
		for x := range w.Terminal.Width() {
			if c := w.Terminal.CellAt(x, y); c != nil {
				sb.WriteString(c.Content)
			}
		}
	}
	return strings.Contains(sb.String(), needle)
}

func TestAttachDeferredWorkspacesAndRemoteHistory(t *testing.T) {
	name, cols, rows := setupAttachPanesDaemon(t, 6, 3)
	cfg := config.DefaultConfig()
	kb := config.NewKeybindRegistry(cfg)

	client := session.NewTUIClient()
	if err := client.Connect("test", cols, rows); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Detach()
		_ = client.Close()
	})
	state, err := client.AttachSession(name, false, cols, rows)
	if err != nil {
		t.Fatalf("attach: %v", err)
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
	t.Cleanup(func() {
		for _, w := range m.Windows {
			w.Close()
		}
		m.Cleanup()
	})
	if err := m.RestoreFromState(state); err != nil {
		t.Fatalf("RestoreFromState: %v", err)
	}
	if err := m.RestoreTerminalStates(); err != nil {
		t.Fatalf("RestoreTerminalStates: %v", err)
	}
	if err := m.SetupPTYOutputHandlers(); err != nil {
		t.Fatalf("SetupPTYOutputHandlers: %v", err)
	}

	ws1Count, ws2Count := 0, 0
	for _, w := range m.Windows {
		if w.Workspace == 1 {
			ws1Count++
			if !screenContainsText(w, "ATTACH20_READY") {
				t.Fatalf("workspace 1 pane %s missing visible screen content", w.ID)
			}
			w.RLockIO()
			sbLen := w.ScrollbackLen()
			hr := w.ReadHistory(sbLen-10, sbLen)
			w.RUnlockIO()
			if sbLen < 5000 {
				t.Fatalf("workspace 1 pane %s scrollback len = %d, want >= 5000", w.ID, sbLen)
			}
			if hr != nil {
				gotRows := 0
				if err := hr.Rows(context.Background(), func(int, uv.Line, bool, bool) { gotRows++ }); err != nil {
					t.Fatalf("remote history read failed: %v", err)
				}
				if gotRows != 10 {
					t.Fatalf("remote history read returned %d rows, want 10", gotRows)
				}
			}
		} else if w.Workspace == 2 {
			ws2Count++
			if !screenContainsText(w, "ATTACH20_READY") || w.ScrollbackLenSync() < 5000 {
				t.Fatalf("hidden pane %s lost its screen or history", w.ID)
			}
			if m.SubscribedPTYs[w.PTYID] {
				t.Fatalf("workspace 2 pane %s subscribed before switch", w.ID)
			}
		}
	}
	if ws1Count != 2 || ws2Count != 2 {
		t.Fatalf("unexpected workspace counts: ws1=%d ws2=%d", ws1Count, ws2Count)
	}

	m.SwitchToWorkspace(2)
	for _, w := range m.Windows {
		if w.Workspace != 2 {
			continue
		}
		if !screenContainsText(w, "ATTACH20_READY") {
			t.Fatalf("workspace 2 pane %s missing content after switch", w.ID)
		}
		deadline := time.Now().Add(2 * time.Second)
		sbLen := 0
		for time.Now().Before(deadline) {
			w.RLockIO()
			sbLen = w.ScrollbackLen()
			w.RUnlockIO()
			if sbLen >= 5000 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		w.RLockIO()
		local := w.Terminal.ScrollbackLen()
		w.RUnlockIO()
		if local < 1000 {
			t.Fatalf("workspace 2 pane %s has %d local rows after switch", w.ID, local)
		}
		if sbLen < 5000 {
			t.Fatalf("workspace 2 pane %s scrollback len = %d after switch, want >= 5000", w.ID, sbLen)
		}
	}
}

// BenchmarkAttach20FullPanes measures attaching a default client to a daemon
// session with 20 panes carrying full 10,000-line scrollback histories.
func BenchmarkAttach20FullPanes(b *testing.B) {
	for _, tc := range []struct {
		name       string
		workspaces int
	}{
		{name: "5-workspaces", workspaces: 5},
		{name: "1-workspace", workspaces: 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			name, cols, rows := setupAttach20PanesDaemon(b, tc.workspaces)
			cfg := config.DefaultConfig()
			kb := config.NewKeybindRegistry(cfg)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				client := session.NewTUIClient()
				if err := client.Connect("test", cols, rows); err != nil {
					b.Fatalf("connect: %v", err)
				}
				state, err := client.AttachSession(name, false, cols, rows)
				if err != nil {
					_ = client.Close()
					b.Fatalf("attach: %v", err)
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
				if err := m.RestoreFromState(state); err != nil {
					_ = client.Close()
					b.Fatalf("RestoreFromState: %v", err)
				}
				if err := m.RestoreTerminalStates(); err != nil {
					_ = client.Close()
					b.Fatalf("RestoreTerminalStates: %v", err)
				}
				if err := m.SetupPTYOutputHandlers(); err != nil {
					_ = client.Close()
					b.Fatalf("SetupPTYOutputHandlers: %v", err)
				}
				if len(m.Windows) != 20 {
					_ = client.Close()
					b.Fatalf("got %d windows, want 20", len(m.Windows))
				}
				b.StopTimer()
				for _, w := range m.Windows {
					w.Close()
				}
				_ = client.Detach()
				_ = client.Close()
				b.StartTimer()
			}
		})
	}
}
