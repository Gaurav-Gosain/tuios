package session

import (
	"fmt"
	"io"
	"log"
	"testing"
	"time"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func setupResurrectBenchDir(tb testing.TB, sessions, panesPerSession, historyLines int) string {
	tb.Helper()
	dir := tb.TempDir()
	tb.Cleanup(useResurrectionDir(dir))
	tb.Setenv("XDG_DATA_HOME", dir)
	tb.Setenv("XDG_STATE_HOME", dir)
	tb.Setenv("XDG_CONFIG_HOME", dir)
	tb.Setenv("SHELL", "/bin/sh")

	src := vt.NewWithScrollback(200, 55, historyLines+55)
	for i := range historyLines + 55 {
		fmt.Fprintf(src, "\x1b[38;5;%d;48;5;%dm[%05d] build target //pkg/service_%02d:test passed in 14ms (cache miss)\x1b[0m\r\n",
			16+(i%216), 232+(i%24), i, i%64)
	}
	histState := snapshot.CaptureHistory(src, historyLines).State(historyLines)
	_ = src.Close()
	rawHist, err := encodeHistory(&savedHistory{
		Version: historyVersion,
		SavedAt: time.Now(),
		State:   histState,
	})
	if err != nil {
		tb.Fatal(err)
	}

	cwd := tb.TempDir()
	for s := range sessions {
		name := fmt.Sprintf("bench-s%02d", s)
		wins := make([]WindowState, panesPerSession)
		for p := range panesPerSession {
			wid := fmt.Sprintf("win-%02d-%02d", s, p)
			wins[p] = WindowState{
				ID:        wid,
				Title:     fmt.Sprintf("pane-%d", p),
				Width:     202,
				Height:    57,
				Workspace: 1 + p%3,
				Cwd:       cwd,
				StartDir:  cwd,
			}
			hp, err := historyPath(name, wid)
			if err != nil {
				tb.Fatal(err)
			}
			if err := writePrivateFile(hp, rawHist); err != nil {
				tb.Fatal(err)
			}
		}
		st := &SessionState{
			Name:             name,
			Width:            202,
			Height:           57,
			CurrentWorkspace: 1,
			NumWorkspaces:    9,
			Windows:          wins,
			StartDir:         cwd,
			MessageLog:       true,
			LastUsed:         time.Now().Unix(),
		}
		if err := SaveSessionForResurrection(st); err != nil {
			tb.Fatal(err)
		}
	}
	return dir
}

func TestParallelRestorePreservesOrderAndHistory(t *testing.T) {
	setupResurrectBenchDir(t, 4, 5, 200)
	d := NewDaemon(&DaemonConfig{
		SocketPath: t.TempDir() + "/d.sock",
		History:    HistoryPolicy{Enabled: true, Lines: 200, Bytes: 2 << 20},
	})
	t.Cleanup(d.Stop)

	d.restoreAllSessions()

	names := d.manager.SessionNames()
	if len(names) != 4 {
		t.Fatalf("restored %d sessions, want 4", len(names))
	}
	for s := range 4 {
		wantName := fmt.Sprintf("bench-s%02d", s)
		if names[s] != wantName {
			t.Fatalf("session %d name = %q, want %q", s, names[s], wantName)
		}
		sess := d.manager.GetSession(wantName)
		if sess == nil {
			t.Fatalf("missing session %q", wantName)
		}
		st := sess.GetState()
		if len(st.Windows) != 5 {
			t.Fatalf("session %q restored %d windows, want 5", wantName, len(st.Windows))
		}
		for p := range 5 {
			wantID := fmt.Sprintf("win-%02d-%02d", s, p)
			if st.Windows[p].ID != wantID {
				t.Fatalf("session %q window %d id = %q, want %q", wantName, p, st.Windows[p].ID, wantID)
			}
			pty := sess.GetPTY(st.Windows[p].PTYID)
			if pty == nil {
				t.Fatalf("session %q window %q missing PTY", wantName, wantID)
			}
			pty.terminalMu.RLock()
			sbLen := pty.terminal.ScrollbackLen()
			pty.terminalMu.RUnlock()
			if sbLen < 150 {
				t.Fatalf("session %q window %q scrollback len = %d, want >= 150", wantName, wantID, sbLen)
			}
		}
	}
}

func BenchmarkRestoreAllSessions(b *testing.B) {
	setupResurrectBenchDir(b, 4, 5, 1000)
	prevLog := log.Writer()
	log.SetOutput(io.Discard)
	b.Cleanup(func() { log.SetOutput(prevLog) })
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		sock := b.TempDir() + "/d.sock"
		d := NewDaemon(&DaemonConfig{
			SocketPath: sock,
			History:    HistoryPolicy{Enabled: true, Lines: 1000, Bytes: 2 << 20},
		})
		d.restoreAllSessions()
		b.StopTimer()
		d.Stop()
		b.StartTimer()
	}
}
