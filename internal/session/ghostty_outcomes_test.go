//go:build ghostty

package session

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

func TestGhosttyPaneHistoryIDs(t *testing.T) {
	term := vt.NewWithScrollback(20, 3, 5)
	defer term.Close()
	p := &PTY{terminal: term}
	_, _ = term.Write([]byte(strings.Repeat("line\r\n", 20)))
	_, first, ok := p.GetTerminalStateIDs(2)
	if !ok || first != 16 {
		t.Fatalf("first ID %d, available %v, want 16", first, ok)
	}
	rows, start, oldest, ok := p.historyRows(first, 2)
	if !ok || start != 14 || oldest != 13 || strings.Count(rows, "line") != 2 {
		t.Fatalf("start %d, oldest %d, available %v, rows %q", start, oldest, ok, rows)
	}
	term.SetScrollbackBase(-40)
	_, _ = term.Write([]byte("12345678901234567890abc\r\n\r\n\r\n"))
	rows, start, oldest, ok = p.historyRows(22, 2)
	if !ok || start != 20 || oldest != 17 || rows != "12345678901234567890abc\r\n" {
		t.Fatalf("after a rebase and a wrap: start %d, oldest %d, available %v, rows %q", start, oldest, ok, rows)
	}
}
