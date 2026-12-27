//go:build !windows

package session

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestFloodResizeAndHistory(t *testing.T) {
	testFloodHistory(t, 1)
}

func BenchmarkFloodResizeAndHistory60(b *testing.B) {
	for b.Loop() {
		testFloodHistory(b, 60)
	}
}

func testFloodHistory(t testing.TB, count int) {
	t.Helper()
	s, err := NewSession("flood", &SessionConfig{ScrollbackLines: 3000}, 64, 12)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	panes := make([]*PTY, count)
	for i := range panes {
		id := fmt.Sprintf("flood%03d", i)
		cmd := []string{"/bin/sh", "-c", `read start
awk -v id="$1" 'BEGIN { for (i = 0; i < 2400; i++) printf "%s-%04d abcdefghijklmnopqrstuvwxyz\n", id, i }'
read finish`, "flood", id}
		p, err := s.createPTY(64, 12, ptySpawn{windowID: id, command: cmd})
		if err != nil {
			t.Fatal(err)
		}
		panes[i] = p
	}
	for _, p := range panes {
		if _, err := p.Write([]byte("\n")); err != nil {
			t.Fatal(err)
		}
	}
	const snapshotRows = 8
	deadline := time.Now().Add(90 * time.Second)
	for round := 0; ; round++ {
		complete := true
		for _, p := range panes {
			if err := p.Resize(48+round%3*8, 10+round%4); err != nil {
				t.Fatal(err)
			}
			st, first, ok := p.GetTerminalStateIDs(snapshotRows)
			if st == nil {
				t.Fatal("The pane has no screen.")
			}
			if !ok {
				first = int64(snapshotScrollbackFirst(st.ScrollbackLen, snapshotRows))
			}
			if first > 32 {
				rows, start, ok := floodHistoryRows(p, first, 32)
				if !ok || start != first-32 || !strings.Contains(rows, p.windowID) {
					t.Fatalf("%s lost history before row %d (snapshot %dx%d, history %d, start %d, ok %v, bytes %d)", p.windowID, first, st.Width, st.Height, st.ScrollbackLen, start, ok, len(rows))
				}
			}
			if !bytes.Contains(SnapshotVT(st), []byte(p.windowID+"-2399")) {
				complete = false
				if time.Now().After(deadline) {
					t.Fatalf("%s did not show the last row at sequence %d", p.windowID, st.Seq)
				}
			}
		}
		if complete && round >= 3 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	for _, p := range panes {
		if err := p.flushVT(t.Context()); err != nil {
			t.Fatal(err)
		}
		st := p.GetTerminalState(1, 0)
		rows, start, ok := floodHistoryRows(p, int64(st.ScrollbackLen), st.ScrollbackLen)
		lines := strings.FieldsFunc(rows, func(r rune) bool { return r == '\r' || r == '\n' })
		if !ok || start != 0 || len(lines) < 2400-st.Height {
			t.Fatalf("%s returned %d history rows from %d, ok = %v", p.windowID, len(lines), start, ok)
		}
		for _, row := range st.Screen {
			var b strings.Builder
			for _, cell := range row {
				b.WriteString(cell.Content)
			}
			if line := strings.TrimRight(b.String(), " "); line != "" {
				lines = append(lines, line)
			}
		}
		if len(lines) != 2400 {
			t.Fatalf("%s returned %d numbered rows, want 2400", p.windowID, len(lines))
		}
		for i, line := range lines {
			if want := fmt.Sprintf("%s-%04d abcdefghijklmnopqrstuvwxyz", p.windowID, i); line != want {
				t.Fatalf("row %d is %q, want %q", i, line, want)
			}
		}
	}
}

func floodHistoryRows(p *PTY, before int64, count int) (string, int64, bool) {
	p.terminalMu.RLock()
	if _, numbered := p.terminal.(historyCounter); numbered {
		p.terminalMu.RUnlock()
		rows, start, _, ok := p.historyRows(before, count)
		return rows, start, ok
	}
	defer p.terminalMu.RUnlock()
	end := min(int(before), p.terminal.ScrollbackLen())
	start := max(end-count, 0)
	var b strings.Builder
	p.terminal.ScrollbackRows(start, end, func(_ int, line uv.Line) bool {
		b.WriteString(strings.TrimRight(line.Render(), " "))
		b.WriteByte('\n')
		return true
	})
	return b.String(), int64(start), end == int(before)
}
