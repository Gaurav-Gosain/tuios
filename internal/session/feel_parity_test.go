package session

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"tuios.dev/vt"
)

func loadSessionRecordings(t *testing.T) []struct {
	name string
	data []byte
} {
	t.Helper()
	var out []struct {
		name string
		data []byte
	}
	matches, err := filepath.Glob(filepath.Join("..", "..", "vt", "testdata", "corpus", "*.bin"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(matches)
	for _, m := range matches {
		b, err := os.ReadFile(m)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, struct {
			name string
			data []byte
		}{name: filepath.Base(m), data: b})
	}
	rawPath := filepath.Join("..", "..", "vt", "testdata", "claude_title_ghost.raw")
	if b, err := os.ReadFile(rawPath); err == nil && len(b) > 0 {
		out = append(out, struct {
			name string
			data []byte
		}{name: "claude_title_ghost.raw", data: b})
	}
	return out
}

func recordingPTY(t *testing.T, data []byte) *PTY {
	t.Helper()
	em := vt.NewEmulator(60, 18)
	t.Cleanup(func() { _ = em.Close() })
	em.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	for range 3 {
		for off := 0; off < len(data); off += 4096 {
			_, _ = em.Write(data[off:min(off+4096, len(data))])
		}
		_, _ = em.Write([]byte("\r\n"))
	}
	return &PTY{ID: "rec-pty", terminal: em, width: 60, height: 18, marks: em.SemanticMarkers()}
}

func TestVerbSearchPanesMatchesReferenceOnRecordings(t *testing.T) {
	queries := []struct {
		query string
		mode  string
	}{
		{"a", "smart"},
		{"commit", "sensitive"},
		{"COMMIT", "insensitive"},
		{"the ", "smart"},
		{"NO_SUCH_PATTERN_XYZ", "insensitive"},
		{"日", "smart"},
	}

	for _, rec := range loadSessionRecordings(t) {
		t.Run(rec.name, func(t *testing.T) {
			d := NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: true})
			p := recordingPTY(t, rec.data)
			sess := &Session{
				ID:   "rec-sess",
				ptys: map[string]*PTY{"rec-pty": p},
				state: &SessionState{
					Name:             "rec",
					SessionID:        "rec-sess",
					Width:            60,
					Height:           18,
					CurrentWorkspace: 1,
					Windows: []WindowState{{
						ID:        "rec-win",
						Title:     "rec",
						PTYID:     "rec-pty",
						Width:     62,
						Height:    20,
						Workspace: 1,
					}},
				},
			}
			sname := "rec"
			sess.name.Store(&sname)
			d.manager.mu.Lock()
			d.manager.sessions[sname] = sess
			d.manager.mu.Unlock()

			cs := &connState{}
			for _, tc := range queries {
				paramsLit, _ := json.Marshal(map[string]any{"query": tc.query, "regex": false, "case": tc.mode})
				got, verr := d.verbSearchPanes(cs, paramsLit)
				if verr != nil {
					t.Fatalf("literal %+v: %v", tc, verr)
				}
				paramsRe, _ := json.Marshal(map[string]any{"query": regexp.QuoteMeta(tc.query), "regex": true, "case": tc.mode})
				want, verr := d.verbSearchPanes(cs, paramsRe)
				if verr != nil {
					t.Fatalf("regex %+v: %v", tc, verr)
				}
				gb, _ := json.Marshal(got)
				wb, _ := json.Marshal(want)
				if !bytes.Equal(gb, wb) {
					t.Fatalf("query=%q mode=%s:\ngot:  %s\nwant: %s", tc.query, tc.mode, gb, wb)
				}
			}
		})
	}
}

func TestStreamStatePackedMatchesUnpackedOnRecordings(t *testing.T) {
	for _, rec := range loadSessionRecordings(t) {
		t.Run(rec.name, func(t *testing.T) {
			p := recordingPTY(t, rec.data)
			for _, depth := range []int{-1, 0, 50, 1000} {
				gotSt, gotFirst, gotIDs, _ := p.streamState(depth, false)
				if !gotSt.Packed() {
					t.Fatalf("depth=%d: streamState returned unpacked state", depth)
				}
				wantSt := p.GetTerminalState(depth, 0)
				hc := p.terminal.(historyCounter)
				wantFirst := hc.HistoryDropped() + int64(wantSt.ScrollbackLen-len(wantSt.Scrollback))
				if !gotIDs || gotFirst != wantFirst {
					t.Fatalf("depth=%d: first=(%d,%v), want (%d,true)", depth, gotFirst, gotIDs, wantFirst)
				}
				gotReplay := SnapshotVT(gotSt)
				wantReplay := SnapshotVT(wantSt)
				if !bytes.Equal(gotReplay, wantReplay) {
					t.Fatalf("depth=%d: SnapshotVT mismatch (%d vs %d bytes)", depth, len(gotReplay), len(wantReplay))
				}
			}
		})
	}
}

var _ = time.Second
