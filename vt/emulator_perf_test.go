package vt_test

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

const (
	perfCols = 207
	perfRows = 55
)

// BenchmarkEmulatorWriteHeavyOutput measures the parse-and-apply path under the
// output shapes a working day produces: a plain build log, a colourised one,
// and a full-screen application repainting itself.
func BenchmarkEmulatorWriteHeavyOutput(b *testing.B) {
	plain := []byte(strings.Repeat("compiling package github.com/example/project/internal/thing\r\n", 32))

	var colored strings.Builder
	for i := range 32 {
		fmt.Fprintf(&colored, "\x1b[38;5;%dmok\x1b[m   github.com/example/project/pkg%02d\t0.0%02ds\r\n",
			32+(i%6), i, i%10)
	}
	coloredBytes := []byte(colored.String())

	var repaint strings.Builder
	repaint.WriteString("\x1b[H")
	for y := 1; y <= perfRows; y++ {
		fmt.Fprintf(&repaint, "\x1b[%d;1H\x1b[48;5;%dm\x1b[38;5;15m%s\x1b[m",
			y, 16+(y%200), strings.Repeat("x", perfCols-1))
	}
	repaintBytes := []byte(repaint.String())

	cases := []struct {
		name string
		data []byte
	}{
		{"plain-log", plain},
		{"colored-log", coloredBytes},
		{"fullscreen-repaint", repaintBytes},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			emu := vt.NewEmulator(perfCols, perfRows)
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.data)))
			b.ResetTimer()
			for b.Loop() {
				_, _ = emu.Write(tc.data)
			}
		})
	}
}

// BenchmarkEmulatorShortLineScroll is the flood case, and the one that decides
// how a multiplexer feels while a pane is dumping output.
//
// It differs from BenchmarkEmulatorScrollThroughput only in line length, and
// that is the whole point: a long line amortises the scroll over the printing,
// a short one does not. `yes`, a build log and a test runner all print a dozen
// characters and a newline, so the screen scrolls once every few graphemes and
// the per-scroll cost, rather than the per-character cost, is what the pane is
// paying. A CPU profile of the real client with three panes flooding put half
// of all time in the scroll path, which the long-line benchmark cannot see.
func BenchmarkEmulatorShortLineScroll(b *testing.B) {
	line := []byte("tuiosflood\r\n")

	b.Run("with-scrollback", func(b *testing.B) {
		emu := vt.NewEmulator(perfCols, perfRows)
		emu.SetScrollbackMaxLines(10000)
		b.ReportAllocs()
		b.SetBytes(int64(len(line)))
		b.ResetTimer()
		for b.Loop() {
			_, _ = emu.Write(line)
		}
	})

	b.Run("alt-screen-no-scrollback", func(b *testing.B) {
		emu := vt.NewEmulator(perfCols, perfRows)
		_, _ = emu.Write([]byte("\x1b[?1049h"))
		b.ReportAllocs()
		b.SetBytes(int64(len(line)))
		b.ResetTimer()
		for b.Loop() {
			_, _ = emu.Write(line)
		}
	})
}

// BenchmarkSemanticMarkerTrim is the cost a full scrollback ring pays per
// dropped line to keep the OSC 133 marks pointing at their lines. It runs once
// per line of a flood, so it has to be constant, whatever the number of marks
// a long shell session has left behind.
func BenchmarkSemanticMarkerTrim(b *testing.B) {
	for _, marks := range []int{0, 1000} {
		b.Run(fmt.Sprintf("markers-%d", marks), func(b *testing.B) {
			l := vt.NewSemanticMarkerList(10000)
			for i := range marks {
				l.Add(vt.SemanticMarker{Type: vt.MarkerPromptStart, AbsLine: 1<<40 + i})
			}
			b.ReportAllocs()
			for b.Loop() {
				l.AdjustForScrollbackTrim(1)
			}
		})
	}
}

// BenchmarkEmulatorScrollFill is a new pane that scrolls a coloured log of
// 20,000 lines: it fills the default 10,000 line ring and then evicts from it.
// It is the perf budget for the scroll path. Each line used to allocate its own
// scrollback buffer while the ring filled, 10,421 allocations per run; the
// budget is a few hundred, for the emulator, the grid, the blocks the lines
// are cut from and the ring's line headers. The steady state, with the ring
// full, is BenchmarkEmulatorScrollThroughput.
func BenchmarkEmulatorScrollFill(b *testing.B) {
	var log strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&log, "\x1b[32m%6d\x1b[0m INFO request handled path=/api/v1/items/%d status=200 dur=%dms\r\n", i, i*7, i%97)
	}
	data := []byte(log.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		emu := vt.NewEmulator(158, 40)
		_, _ = emu.Write(data)
		_ = emu.Close()
	}
}

// BenchmarkEmulatorScrollThroughput measures sustained scrolling, where every
// line written pushes one into scrollback. Scrollback retention is what makes
// this different from a plain write: the cost per line includes moving a line
// out of the active grid and into the ring.
func BenchmarkEmulatorScrollThroughput(b *testing.B) {
	line := []byte(strings.Repeat("output line with some length to it ", 5) + "\r\n")

	b.Run("region-from-top", func(b *testing.B) {
		emu := vt.NewEmulator(perfCols, perfRows)
		emu.SetScrollbackMaxLines(10000)
		_, _ = fmt.Fprintf(emu, "\x1b[1;%dr\x1b[%d;1H", perfRows-1, perfRows-1)
		b.ReportAllocs()
		b.SetBytes(int64(len(line)))
		b.ResetTimer()
		for b.Loop() {
			_, _ = emu.Write(line)
		}
	})

	b.Run("with-scrollback", func(b *testing.B) {
		emu := vt.NewEmulator(perfCols, perfRows)
		emu.SetScrollbackMaxLines(10000)
		b.ReportAllocs()
		b.SetBytes(int64(len(line)))
		b.ResetTimer()
		for b.Loop() {
			_, _ = emu.Write(line)
		}
	})

	b.Run("alt-screen-no-scrollback", func(b *testing.B) {
		emu := vt.NewEmulator(perfCols, perfRows)
		_, _ = emu.Write([]byte("\x1b[?1049h"))
		b.ReportAllocs()
		b.SetBytes(int64(len(line)))
		b.ResetTimer()
		for b.Loop() {
			_, _ = emu.Write(line)
		}
	})
}
