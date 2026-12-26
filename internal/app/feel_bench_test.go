package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"tuios.dev/vt"
)

func feelAppHistoryBytes(lines int) []byte {
	var b strings.Builder
	for i := range lines {
		switch i % 4 {
		case 0:
			fmt.Fprintf(&b, "\x1b[32m[%05d/99999]\x1b[0m CC src/module_%03d/file_%05d.c -o build/obj/%x.o -O2 -Wall\r\n",
				i, i%97, i*7919%100003, i*2654435761)
		case 1:
			fmt.Fprintf(&b, "\x1b[38;5;208mWARN\x1b[0m  [%05d] long wrapped line: %s\r\n", i, strings.Repeat("checking graph edge ", 7))
		case 2:
			fmt.Fprintf(&b, "\x1b[38;2;97;175;239mINFO\x1b[0m  [%05d] 日本語テスト deploy 🚀 \x1b]8;id=l;https://example.com/%d\x1b\\doc-%d\x1b]8;;\x1b\\\r\n", i, i%10, i)
		default:
			fmt.Fprintf(&b, "      [%05d] plain log line value=%d status=ok\r\n", i, i*13)
		}
	}
	return []byte(b.String())
}

func BenchmarkFeelAttach10FullPanes(b *testing.B) {
	b.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(b))
	b.Setenv("SHELL", rigShell())
	b.Setenv("PS1", "$ ")

	payloadPath := filepath.Join(b.TempDir(), "pane_payload.txt")
	payload := append(feelAppHistoryBytes(vt.DefaultScrollbackSize+100), []byte("FEEL_READY_SENTINEL\r\n")...)
	if err := os.WriteFile(payloadPath, payload, 0o600); err != nil {
		b.Fatalf("write payload: %v", err)
	}

	d := session.NewDaemon(&session.DaemonConfig{
		Version:            "test",
		DisableAutoRestore: true,
		WindowSize:         config.WindowSizeSmallest,
	})
	if err := d.Start(); err != nil {
		b.Fatalf("daemon start: %v", err)
	}
	b.Cleanup(d.Stop)

	const (
		cols   = 122
		rows   = 42
		nPanes = 10
		name   = "feel-attach"
	)

	boot := session.NewTUIClient()
	if err := boot.Connect("test", cols, rows); err != nil {
		b.Fatalf("bootstrap connect: %v", err)
	}
	if err := boot.CreateDetachedSession(name, cols, rows); err != nil {
		b.Fatalf("create session: %v", err)
	}
	if _, err := boot.AttachSession(name, false, cols, rows); err != nil {
		b.Fatalf("bootstrap attach: %v", err)
	}
	boot.StartReadLoop()
	for range nPanes - 1 {
		if err := boot.SendIntent("NewWindow"); err != nil {
			b.Fatalf("new window: %v", err)
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	var sessState *session.SessionState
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
	b.Fatalf("timed out waiting for %d windows", nPanes)
windowsReady:
	_ = boot.Detach()
	_ = boot.Close()

	ctl := session.NewTUIClient()
	if err := ctl.Connect("test", cols, rows); err != nil {
		b.Fatalf("ctl connect: %v", err)
	}
	var err error
	sessState, err = ctl.AttachSession(name, false, cols, rows)
	if err != nil {
		b.Fatalf("ctl attach: %v", err)
	}
	ctl.StartReadLoop()
	cmdBytes := []byte(fmt.Sprintf("cat %q\n", payloadPath))
	for _, w := range sessState.Windows {
		if err := ctl.WritePTY(w.PTYID, cmdBytes); err != nil {
			b.Fatalf("write pty: %v", err)
		}
	}
	deadline = time.Now().Add(30 * time.Second)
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
					if strings.Contains(sb.String(), "FEEL_READY_SENTINEL") {
						break
					}
				}
			}
			if time.Now().After(deadline) {
				b.Fatalf("timed out filling pane %s", w.PTYID)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	_ = ctl.Detach()
	_ = ctl.Close()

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
		m.SnapshotScrollback = session.DefaultStateScrollback
		if err := m.RestoreFromState(state); err != nil {
			_ = client.Close()
			b.Fatalf("RestoreFromState: %v", err)
		}
		if err := m.RestoreTerminalStates(); err != nil {
			_ = client.Close()
			b.Fatalf("RestoreTerminalStates: %v", err)
		}
		if len(m.Windows) != nPanes {
			_ = client.Close()
			b.Fatalf("got %d windows, want %d", len(m.Windows), nPanes)
		}
		b.StopTimer()
		for _, w := range m.Windows {
			w.Close()
		}
		_ = client.Detach()
		_ = client.Close()
		b.StartTimer()
	}
}
