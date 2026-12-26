package vt_test

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestScrollbackTextMatchesDecodedLines checks that fast AppendScrollbackText
// and ScrollbackText match ScrollbackLine(i).String() across plain, styled,
// hyperlinked, wide, emoji, and compressed chunks.
func TestScrollbackTextMatchesDecodedLines(t *testing.T) {
	e := vt.NewEmulator(48, 8)
	defer func() { _ = e.Close() }()
	e.SetScrollbackMaxLines(2000)

	var b strings.Builder
	for i := range 1500 {
		switch i % 6 {
		case 0:
			fmt.Fprintf(&b, "plain line %04d with trailing spaces    \r\n", i)
		case 1:
			fmt.Fprintf(&b, "\x1b[32mcolored %04d  \x1b[0m   \r\n", i)
		case 2:
			fmt.Fprintf(&b, "\x1b]8;id=l%d;https://example.com/%d\x1b\\link %d  \x1b]8;;\x1b\\  \r\n", i, i, i)
		case 3:
			fmt.Fprintf(&b, "日本語 %04d 🚀 cafe\u0301   \r\n", i)
		case 4:
			fmt.Fprintf(&b, "\x1b[38;2;10;200;100mrgb\x1b[m\tcol\t%d\r\n", i)
		case 5:
			b.WriteString(strings.Repeat(" ", 40))
			b.WriteString("\r\n")
		}
	}
	if _, err := e.WriteString(b.String()); err != nil {
		t.Fatalf("WriteString: %v", err)
	}

	var gotAll strings.Builder
	e.AppendScrollbackText(&gotAll)

	var wantAll strings.Builder
	n := e.ScrollbackLen()
	for i := range n {
		wantAll.WriteString(e.ScrollbackLine(i).String())
		wantAll.WriteByte('\n')
	}
	if gotAll.String() != wantAll.String() {
		t.Fatalf("AppendScrollbackText mismatch: got len %d, want len %d", gotAll.Len(), wantAll.Len())
	}

	count := 0
	e.ScrollbackText(0, n, func(idx, width int, cells []vt.TextCell) bool {
		line := e.ScrollbackLine(idx)
		if width != len(line) {
			t.Fatalf("line %d width %d, want %d", idx, width, len(line))
		}
		var sb strings.Builder
		for _, tc := range cells {
			sb.Write(tc.Content)
		}
		got := strings.TrimRight(sb.String(), " ")
		want := strings.TrimRight(line.String(), " ")
		if got != want {
			t.Fatalf("line %d ScrollbackText = %q, want %q", idx, got, want)
		}
		count++
		return true
	})
	if count != n {
		t.Fatalf("ScrollbackText visited %d lines, want %d", count, n)
	}
}
