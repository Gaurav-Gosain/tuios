package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func feelHistoryBytes(lines int) []byte {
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

func feelFilledPTY(tb testing.TB, id string, cols, rows, lines int) *PTY {
	tb.Helper()
	em := vt.NewEmulator(cols, rows)
	tb.Cleanup(func() { _ = em.Close() })
	em.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	data := feelHistoryBytes(lines)
	for off := 0; off < len(data); off += 32 * 1024 {
		_, _ = em.Write(data[off:min(off+32*1024, len(data))])
	}
	return &PTY{ID: id, terminal: em, width: cols, height: rows, marks: em.SemanticMarkers()}
}

func feelDaemonWithPanes(tb testing.TB, nPanes, lines int) (*Daemon, *Session, []*PTY) {
	tb.Helper()
	d := NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: true})
	sess := &Session{
		ID:   "feel-sess-1",
		ptys: make(map[string]*PTY, nPanes),
		state: &SessionState{
			Name:             "feel",
			SessionID:        "feel-sess-1",
			Width:            120,
			Height:           40,
			CurrentWorkspace: 1,
		},
	}
	sessName := "feel"
	sess.name.Store(&sessName)
	ptys := make([]*PTY, nPanes)
	for i := range nPanes {
		ptyID := fmt.Sprintf("feel-pty-%02d", i)
		winID := fmt.Sprintf("feel-win-%02d", i)
		p := feelFilledPTY(tb, ptyID, 120, 40, lines)
		sess.ptys[ptyID] = p
		sess.state.Windows = append(sess.state.Windows, WindowState{
			ID:        winID,
			Title:     fmt.Sprintf("pane-%d", i),
			PTYID:     ptyID,
			Width:     122,
			Height:    42,
			Workspace: 1,
		})
		ptys[i] = p
	}
	d.manager.mu.Lock()
	d.manager.sessions[sess.Name()] = sess
	d.manager.mu.Unlock()
	return d, sess, ptys
}

func BenchmarkFeelVerbSearchPanes10k(b *testing.B) {
	d, _, _ := feelDaemonWithPanes(b, 1, vt.DefaultScrollbackSize+200)
	cs := &connState{}

	b.Run("hit", func(b *testing.B) {
		params, _ := json.Marshal(map[string]any{"query": "module_042/file_", "case": "sensitive"})
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			res, verr := d.verbSearchPanes(cs, params)
			if verr != nil {
				b.Fatalf("verbSearchPanes: %v", verr)
			}
			m := res.(map[string]any)
			if len(m["matches"].([]map[string]any)) == 0 {
				b.Fatal("expected matches")
			}
		}
	})

	b.Run("miss", func(b *testing.B) {
		params, _ := json.Marshal(map[string]any{"query": "NO_SUCH_PATTERN_XYZ", "case": "insensitive"})
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			res, verr := d.verbSearchPanes(cs, params)
			if verr != nil {
				b.Fatalf("verbSearchPanes: %v", verr)
			}
			m := res.(map[string]any)
			if len(m["matches"].([]map[string]any)) != 0 {
				b.Fatal("unexpected match")
			}
		}
	})
}

func BenchmarkFeelStreamAttach10FullPanes(b *testing.B) {
	_, _, ptys := feelDaemonWithPanes(b, 10, vt.DefaultScrollbackSize+200)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		total := 0
		for _, p := range ptys {
			st, _, _, _ := p.streamState(DefaultStateScrollback, false)
			total += len(SnapshotVT(st))
		}
		if total == 0 {
			b.Fatal("empty replay")
		}
	}
}
