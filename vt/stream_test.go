package vt_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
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
			b.WriteString(strings.Repeat("x", 40))
			b.WriteString("\r\n")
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

// TestStreamSimpleLinesPreservesImagesMarksLinksSearchAndLog proves that
// direct Write-to-Scrollback streaming preserves image markers, OSC 133 shell
// marks, OSC 8 hyperlinks, search text streams, and history/pane-log views
// identically to single-byte writes, both before and after scrollback trim.
func TestStreamSimpleLinesPreservesImagesMarksLinksSearchAndLog(t *testing.T) {
	var burst strings.Builder
	for i := range 90 {
		if i%3 == 0 {
			fmt.Fprintf(&burst, "\x1b[32mline-%03d\x1b[0m\tcol\r\n", i)
		} else {
			fmt.Fprintf(&burst, "plain-log-line-%03d payload\r\n", i)
		}
	}
	burstBytes := []byte(burst.String())

	for _, maxSB := range []int{40, 200} {
		t.Run(fmt.Sprintf("maxSB-%d", maxSB), func(t *testing.T) {
			ref := vt.NewEmulator(40, 8)
			defer func() { _ = ref.Close() }()
			ref.SetScrollbackMaxLines(maxSB)

			whole := vt.NewEmulator(40, 8)
			defer func() { _ = whole.Close() }()
			whole.SetScrollbackMaxLines(maxSB)

			var refShifts, wholeShifts []string
			ref.SetLineShiftFunc(func(alt bool, y, n int, area uv.Rectangle) {
				refShifts = append(refShifts, fmt.Sprintf("%v:%d:%d:%v", alt, y, n, area))
			})
			whole.SetLineShiftFunc(func(alt bool, y, n int, area uv.Rectangle) {
				wholeShifts = append(wholeShifts, fmt.Sprintf("%v:%d:%d:%v", alt, y, n, area))
			})

			var refMarkCB, wholeMarkCB []vt.SemanticMarker
			ref.SetCallbacks(vt.Callbacks{SemanticMark: func(m vt.SemanticMarker) {
				m.At = 0
				refMarkCB = append(refMarkCB, m)
			}})
			whole.SetCallbacks(vt.Callbacks{SemanticMark: func(m vt.SemanticMarker) {
				m.At = 0
				wholeMarkCB = append(wholeMarkCB, m)
			}})

			setup := func(e *vt.Emulator) {
				_, _ = e.WriteString("\x1b]133;A\x07$ \x1b]133;B\x07run-job\x1b]133;C\x07\r\n")
				_, _ = e.WriteString("see \x1b]8;id=lnk1;https://example.com/a\x1b\\docs\x1b]8;;\x1b\\ ok\r\n")
				e.PlaceImageMarkers(2, 4, 42, true)
				_, _ = e.WriteString("\r\n\x1b[38;5;7m\U0010EEEE\u0305\u0305\x1b[0m kitty-ph\r\n")
				for range 6 {
					_, _ = e.WriteString("pre-scroll\r\n")
				}
			}
			setup(ref)
			setup(whole)

			for i := range burstBytes {
				_, _ = ref.Write(burstBytes[i : i+1])
			}
			_, _ = whole.Write(burstBytes)

			after := []byte("\x1b]133;D;0\x07\x1b]133;A\x07$ \x1b]133;B\x07next\x1b]133;C\x07\r\ndone\r\n")
			for i := range after {
				_, _ = ref.Write(after[i : i+1])
			}
			_, _ = whole.Write(after)

			if whole.ScrollbackLen() != ref.ScrollbackLen() {
				t.Fatalf("ScrollbackLen: got %d, want %d", whole.ScrollbackLen(), ref.ScrollbackLen())
			}
			if whole.HistoryDropped() != ref.HistoryDropped() {
				t.Fatalf("HistoryDropped: got %d, want %d", whole.HistoryDropped(), ref.HistoryDropped())
			}
			wBase, wOK := whole.ScrollbackBase()
			rBase, rOK := ref.ScrollbackBase()
			if wBase != rBase || wOK != rOK {
				t.Fatalf("ScrollbackBase: got (%d,%v), want (%d,%v)", wBase, wOK, rBase, rOK)
			}
			if !slices.Equal(wholeShifts, refShifts) {
				t.Fatalf("lineShifts: got %v, want %v", wholeShifts, refShifts)
			}

			normMarks := func(ms []vt.SemanticMarker) []vt.SemanticMarker {
				for i := range ms {
					ms[i].At = 0
				}
				return ms
			}
			if wm, rm := normMarks(whole.SemanticMarkers().All()), normMarks(ref.SemanticMarkers().All()); !slices.Equal(wm, rm) {
				t.Fatalf("SemanticMarkers.All: got %+v, want %+v", wm, rm)
			}
			if !slices.Equal(wholeMarkCB, refMarkCB) {
				t.Fatalf("SemanticMark callbacks: got %+v, want %+v", wholeMarkCB, refMarkCB)
			}
			if whole.SemanticMarkers().Trimmed() != ref.SemanticMarkers().Trimmed() {
				t.Fatalf("SemanticMarkers.Trimmed: got %d, want %d", whole.SemanticMarkers().Trimmed(), ref.SemanticMarkers().Trimmed())
			}

			var wAppend, rAppend strings.Builder
			whole.AppendScrollbackText(&wAppend)
			ref.AppendScrollbackText(&rAppend)
			if wAppend.String() != rAppend.String() {
				t.Fatalf("AppendScrollbackText mismatch")
			}

			var wText, rText []string
			whole.ScrollbackText(0, whole.ScrollbackLen(), func(i, width int, cells []vt.TextCell) bool {
				var sb strings.Builder
				fmt.Fprintf(&sb, "%d:%d:", i, width)
				for _, c := range cells {
					fmt.Fprintf(&sb, "[%d:%s]", c.Width, string(c.Content))
				}
				wText = append(wText, sb.String())
				return true
			})
			ref.ScrollbackText(0, ref.ScrollbackLen(), func(i, width int, cells []vt.TextCell) bool {
				var sb strings.Builder
				fmt.Fprintf(&sb, "%d:%d:", i, width)
				for _, c := range cells {
					fmt.Fprintf(&sb, "[%d:%s]", c.Width, string(c.Content))
				}
				rText = append(rText, sb.String())
				return true
			})
			if !slices.Equal(wText, rText) {
				t.Fatalf("ScrollbackText mismatch")
			}

			var wRows, rRows []uv.Line
			whole.ScrollbackRows(0, whole.ScrollbackLen(), func(_ int, line uv.Line) bool {
				wRows = append(wRows, slices.Clone(line))
				return true
			})
			ref.ScrollbackRows(0, ref.ScrollbackLen(), func(_ int, line uv.Line) bool {
				rRows = append(rRows, slices.Clone(line))
				return true
			})
			if len(wRows) != len(rRows) {
				t.Fatalf("ScrollbackRows len: got %d, want %d", len(wRows), len(rRows))
			}
			sawImage, sawLink := false, false
			for i := range rRows {
				ww, _ := whole.ScrollbackSoftWrapped(i)
				rw, _ := ref.ScrollbackSoftWrapped(i)
				if ww != rw {
					t.Fatalf("ScrollbackSoftWrapped(%d): got %v, want %v", i, ww, rw)
				}
				for x := range rRows[i] {
					wc, rc := &wRows[i][x], &rRows[i][x]
					if wc.Content != rc.Content || wc.Width != rc.Width || !wc.Style.Equal(&rc.Style) || wc.Link != rc.Link {
						t.Fatalf("row %d col %d: got %+v, want %+v", i, x, *wc, *rc)
					}
					if _, _, _, ok := vt.ParseSixelMarker(wc.Content); ok {
						sawImage = true
					}
					if wc.Link.URL == "https://example.com/a" {
						sawLink = true
					}
				}
			}
			if maxSB == 200 && (!sawImage || !sawLink) {
				t.Fatalf("expected preserved image (%v) and link (%v) in scrollback", sawImage, sawLink)
			}
			if wt, rt := whole.TailText(20), ref.TailText(20); !slices.Equal(wt, rt) {
				t.Fatalf("TailText: got %q, want %q", wt, rt)
			}
		})
	}
}

// TestStreamSimpleLinesEdgeCases covers malformed truncated SGR and REP after
// trailing blank lines so the fast path matches single-byte writes exactly.
func TestStreamSimpleLinesEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{
			name: "truncated-rgb-sgr-with-bg-code",
			data: strings.Repeat("header-line\r\n", 15) + "\x1b[38;2;41mcolored\r\n" + strings.Repeat("after-line\r\n", 15),
		},
		{
			name: "rep-after-blank-tail-lines",
			data: strings.Repeat("abcdef\r\n", 30) + strings.Repeat("\r\n", 10) + "\x1b[5b\r\n",
		},
		{
			name: "open-hyperlink-blocks-streaming",
			data: "\x1b]8;;https://example.com\x1b\\" + strings.Repeat("linked-line\r\n", 40) + "\x1b]8;;\x1b\\\r\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := vt.NewEmulator(40, 10)
			defer func() { _ = ref.Close() }()
			whole := vt.NewEmulator(40, 10)
			defer func() { _ = whole.Close() }()

			_, _ = ref.WriteString(strings.Repeat("init\r\n", 12))
			_, _ = whole.WriteString(strings.Repeat("init\r\n", 12))

			for i := range len(tc.data) {
				_, _ = ref.Write([]byte{tc.data[i]})
			}
			_, _ = whole.WriteString(tc.data)

			if whole.ScrollbackLen() != ref.ScrollbackLen() {
				t.Fatalf("ScrollbackLen: got %d, want %d", whole.ScrollbackLen(), ref.ScrollbackLen())
			}
			for i := range ref.ScrollbackLen() {
				wl, rl := whole.ScrollbackLine(i), ref.ScrollbackLine(i)
				for x := range rl {
					if wl[x].Content != rl[x].Content || wl[x].Width != rl[x].Width || !wl[x].Style.Equal(&rl[x].Style) || wl[x].Link != rl[x].Link {
						t.Fatalf("scrollback (%d,%d): got %+v, want %+v", i, x, wl[x], rl[x])
					}
				}
			}
			for y := range 10 {
				for x := range 40 {
					wc, rc := whole.CellAt(x, y), ref.CellAt(x, y)
					if wc.Content != rc.Content || wc.Width != rc.Width || !wc.Style.Equal(&rc.Style) || wc.Link != rc.Link {
						t.Fatalf("screen (%d,%d): got %+v, want %+v", x, y, *wc, *rc)
					}
				}
			}
			if whole.LastPrinted() != ref.LastPrinted() {
				t.Fatalf("LastPrinted: got %q, want %q", whole.LastPrinted(), ref.LastPrinted())
			}
		})
	}
}

func TestStreamSimpleLinesWrappedRows(t *testing.T) {
	for _, h := range []int{2, 9, 256} {
		t.Run(fmt.Sprint(h), func(t *testing.T) {
			fast, ref := vt.NewEmulator(10, h), vt.NewReferenceEmulatorForTest(10, h)
			defer func() { _ = fast.Close() }()
			defer func() { _ = ref.Close() }()
			lines := strings.Repeat("0123456789  \r\n\x1b[31mred    red\x1b[m  plain\r\nshort\r\n", 300)
			for _, e := range []*vt.Emulator{fast, ref} {
				e.SetScrollbackMaxLines(64)
				_, _ = fmt.Fprintf(e, "\x1b[%d;1H", h)
				_, _ = e.WriteString(lines)
				_, _ = e.WriteString("\x1b[3b")
			}
			diffAssertEqual(t, fast, ref, "after scroll")
			fast.Resize(17, 8)
			ref.Resize(17, 8)
			diffAssertEqual(t, fast, ref, "after reflow")
		})
	}
}
