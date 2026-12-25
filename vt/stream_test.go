package vt_test

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestStreamSimpleLinesEquivalence verifies that direct Write-to-Scrollback
// streaming matches single-byte writes bit-for-bit across screen, scrollback,
// cursor, pen, HistoryDropped, and semantic markers.
func TestStreamSimpleLinesEquivalence(t *testing.T) {
	var b strings.Builder
	for i := range 200 {
		switch i % 7 {
		case 0:
			fmt.Fprintf(&b, "[%04d] plain build line   \r\n", i)
		case 1:
			fmt.Fprintf(&b, "\x1b[32mPASS\x1b[0m\tpkg/mod%d\t0.0%02ds\r\n", i, i%10)
		case 2:
			fmt.Fprintf(&b, "\x1b[31m-\t\tdelete(%d)   \x1b[m   \r\n", i)
		case 3:
			fmt.Fprintf(&b, "\x1b[1;38;2;40;180;50m+\t\tadd(%d)\x1b[0m\r\n", i)
		case 4:
			b.WriteString(strings.Repeat("x", 40) + "\r\n")
		case 5:
			b.WriteString("   \t   \r\n")
		case 6:
			fmt.Fprintf(&b, "\x1b[36mcarry-%d", i)
			b.WriteString("\r\n\x1b[0mafter\r\n")
		}
	}
	data := []byte(b.String())

	for _, maxSB := range []int{50, 1000} {
		t.Run(fmt.Sprintf("maxSB-%d", maxSB), func(t *testing.T) {
			ref := vt.NewEmulator(40, 10)
			defer func() { _ = ref.Close() }()
			ref.SetScrollbackMaxLines(maxSB)

			whole := vt.NewEmulator(40, 10)
			defer func() { _ = whole.Close() }()
			whole.SetScrollbackMaxLines(maxSB)

			_, _ = ref.WriteString("\x1b]133;A\x07prompt\r\n")
			_, _ = whole.WriteString("\x1b]133;A\x07prompt\r\n")

			for i := range data {
				if _, err := ref.Write(data[i : i+1]); err != nil {
					t.Fatalf("ref Write %d: %v", i, err)
				}
			}
			if _, err := whole.Write(data); err != nil {
				t.Fatalf("whole Write: %v", err)
			}

			if whole.ScrollbackLen() != ref.ScrollbackLen() {
				t.Fatalf("ScrollbackLen: got %d, want %d", whole.ScrollbackLen(), ref.ScrollbackLen())
			}
			if whole.HistoryDropped() != ref.HistoryDropped() {
				t.Fatalf("HistoryDropped: got %d, want %d", whole.HistoryDropped(), ref.HistoryDropped())
			}
			for i := range ref.ScrollbackLen() {
				wLine := whole.ScrollbackLine(i)
				rLine := ref.ScrollbackLine(i)
				if len(wLine) != len(rLine) {
					t.Fatalf("scrollback %d len: got %d, want %d", i, len(wLine), len(rLine))
				}
				for x := range rLine {
					wc, rc := &wLine[x], &rLine[x]
					if wc.Content != rc.Content || wc.Width != rc.Width || !wc.Style.Equal(&rc.Style) || wc.Link != rc.Link {
						t.Fatalf("scrollback (%d,%d): got %q w=%d st=%+v, want %q w=%d st=%+v",
							i, x, wc.Content, wc.Width, wc.Style, rc.Content, rc.Width, rc.Style)
					}
				}
			}
			for y := range 10 {
				for x := range 40 {
					wc, rc := whole.CellAt(x, y), ref.CellAt(x, y)
					if wc.Content != rc.Content || wc.Width != rc.Width || !wc.Style.Equal(&rc.Style) {
						t.Fatalf("screen (%d,%d): got %q st=%+v, want %q st=%+v",
							x, y, wc.Content, wc.Style, rc.Content, rc.Style)
					}
				}
			}
			if whole.CursorPosition() != ref.CursorPosition() {
				t.Fatalf("cursor: got %v, want %v", whole.CursorPosition(), ref.CursorPosition())
			}
			wPen, _ := whole.CursorPen()
			rPen, _ := ref.CursorPen()
			if !wPen.Equal(&rPen) {
				t.Fatalf("pen: got %+v, want %+v", wPen, rPen)
			}
			if whole.LastPrinted() != ref.LastPrinted() {
				t.Fatalf("LastPrinted: got %q, want %q", whole.LastPrinted(), ref.LastPrinted())
			}
		})
	}
}
