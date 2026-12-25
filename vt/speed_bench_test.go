package vt_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func speedHistoryPayload(lines int, withMarks bool) []byte {
	var b strings.Builder
	samples := [...]string{
		"\x1b[32mPASS\x1b[0m  compiling tuios.dev/vt/emulator.go -> .build/vt.a (14ms) worker=01 status=ok",
		"\x1b[38;5;208mWARN\x1b[0m  long wrapped diagnostic line: " + strings.Repeat("checking module dependency graph ", 5),
		"\x1b[38;2;97;175;239mINFO\x1b[0m  \x1b]8;id=doc;https://example.com/build\x1b\\https://example.com/build\x1b]8;;\x1b\\ latency=1.4ms",
		"\x1b[1;36mLOG\x1b[0m   日本語テスト deploy 🚀 status ✅ " + strings.Repeat("abcdef0123456789 ", 6),
		"      plain build output line with tabs\tcol1\tcol2\tvalue=1234567890",
	}
	for i := range lines {
		if withMarks && i%20 == 0 {
			fmt.Fprintf(&b, "\x1b]133;A\x07$ \x1b]133;B\x07cmd-%d\x1b]133;C\x07\r\n", i)
		}
		fmt.Fprintf(&b, "[%05d] %s\r\n", i, samples[i%len(samples)])
		if withMarks && i%20 == 19 {
			b.WriteString("\x1b]133;D;0\x07")
		}
	}
	return []byte(b.String())
}

func speedFullScreenFrames(cols, rows, frames int) [][]byte {
	out := make([][]byte, frames)
	for f := range frames {
		var b strings.Builder
		b.WriteString("\x1b[?2026h\x1b[?25l\x1b[H")
		fmt.Fprintf(&b, "\x1b[1;38;2;255;255;255;48;2;30;41;59m TUIOS MONITOR  frame=%04d  cpu=%2d%%  mem=4.2GB  🚀 active \x1b[K\x1b[0m\r\n", f, (f*7)%100)
		b.WriteString("\x1b[38;5;244m╭" + strings.Repeat("─", cols-2) + "╮\x1b[0m\r\n")
		for y := 2; y < rows-2; y++ {
			barLen := ((f + y*3) % 24) + 1
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[38;5;244m│\x1b[0m \x1b[38;2;120;200;255mproc-%02d\x1b[0m ", y+1, y)
			fmt.Fprintf(&b, "\x1b[38;2;80;220;120m%s\x1b[38;5;238m%s\x1b[0m ", strings.Repeat("█", barLen), strings.Repeat("░", 24-barLen))
			fmt.Fprintf(&b, "\x1b[38;5;%dmreq=%06d\x1b[0m  p99=%2d.%dms  日本語:%02d", 30+((y+f)%180), f*100+y, (f+y)%20, (f*3+y)%10, y)
			fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[38;5;244m│\x1b[0m", y+1, cols)
		}
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[38;5;244m╰%s╯\x1b[0m", rows-1, strings.Repeat("─", cols-2))
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[7m [q] quit  [r] refresh  frame %04d / %04d \x1b[K\x1b[0m\x1b[?25h\x1b[?2026l", rows, f+1, frames)
		out[f] = []byte(b.String())
	}
	return out
}

func speedFilledEmulator(cols, rows int, withMarks bool) *vt.Emulator {
	emu := vt.NewEmulator(cols, rows)
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	data := speedHistoryPayload(vt.DefaultScrollbackSize+200, withMarks)
	feedChunked(emu, data, 32*1024)
	return emu
}

func BenchmarkSpeedResize10kHistory(b *testing.B) {
	emu := speedFilledEmulator(120, 40, true)
	defer func() { _ = emu.Close() }()
	emu.SetReflowFunc(func(remap func(int) int) {
		_ = remap(emu.ScrollbackLen() - 1)
	})
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		emu.Resize(60, 40)
		emu.Resize(120, 40)
	}
}

func BenchmarkSpeedSearchHistory(b *testing.B) {
	emu := speedFilledEmulator(120, 40, false)
	defer func() { _ = emu.Close() }()
	needle := []byte("NO_SUCH_PATTERN_XYZ")
	needleStr := "NO_SUCH_PATTERN_XYZ"

	b.Run("scrollback-text", func(b *testing.B) {
		var lineBuf []byte
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			hits := 0
			emu.ScrollbackText(0, emu.ScrollbackLen(), func(_, _ int, row []vt.TextCell) bool {
				lineBuf = lineBuf[:0]
				for _, tc := range row {
					lineBuf = append(lineBuf, tc.Content...)
				}
				if bytes.Contains(lineBuf, needle) {
					hits++
				}
				return true
			})
			if hits != 0 {
				b.Fatal("unexpected hit")
			}
		}
	})

	b.Run("append-text", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			var out strings.Builder
			emu.AppendScrollbackText(&out)
			if strings.Contains(out.String(), needleStr) {
				b.Fatal("unexpected hit")
			}
		}
	})

	b.Run("search-scrollback", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			hits := 0
			emu.SearchScrollback(0, emu.ScrollbackLen(), needleStr, false, func(_, _, _ int) bool {
				hits++
				return true
			})
			if hits != 0 {
				b.Fatal("unexpected hit")
			}
		}
	})

	b.Run("search-scrollback-hit", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			hits := 0
			emu.SearchScrollback(0, emu.ScrollbackLen(), "[05000]", true, func(_, _, _ int) bool {
				hits++
				return true
			})
			if hits == 0 {
				b.Fatal("expected hit")
			}
		}
	})
}

func extractCopyCells(out *strings.Builder, cells uv.Line, wraps, padded bool) {
	if wraps && padded && len(cells) > 0 {
		cells = cells[:len(cells)-1]
	}
	hi := len(cells) - 1
	if !wraps {
		for hi >= 0 && (cells[hi].Content == "" || cells[hi].Content == " ") {
			hi--
		}
	}
	covered := 0
	for x := 0; x <= hi; x++ {
		c := cells[x]
		if covered > 0 {
			covered--
			if c.Content == "" {
				continue
			}
		}
		if c.Content == "" {
			out.WriteByte(' ')
			continue
		}
		out.WriteString(c.Content)
		if c.Width > 1 {
			covered = c.Width - 1
		}
	}
	if !wraps {
		out.WriteByte('\n')
	}
}

func BenchmarkSpeedSelectCopy5k(b *testing.B) {
	emu := speedFilledEmulator(120, 40, false)
	defer func() { _ = emu.Close() }()
	const from, end = 2500, 7500

	b.Run("scrollback-line", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			var out strings.Builder
			for y := from; y < end; y++ {
				wraps, known := emu.ScrollbackSoftWrapped(y)
				wraps = wraps && known && y+1 < end
				padded := wraps && emu.ScrollbackPadded(y)
				extractCopyCells(&out, emu.ScrollbackLine(y), wraps, padded)
			}
			if out.Len() == 0 {
				b.Fatal("empty copy")
			}
		}
	})

	b.Run("scrollback-rows", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			var out strings.Builder
			emu.ScrollbackRows(from, end, func(y int, line uv.Line) bool {
				wraps, known := emu.ScrollbackSoftWrapped(y)
				wraps = wraps && known && y+1 < end
				padded := wraps && emu.ScrollbackPadded(y)
				extractCopyCells(&out, line, wraps, padded)
				return true
			})
			if out.Len() == 0 {
				b.Fatal("empty copy")
			}
		}
	})

	b.Run("scrollback-text", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			var out strings.Builder
			emu.ScrollbackText(from, end, func(y, width int, cells []vt.TextCell) bool {
				wraps, known := emu.ScrollbackSoftWrapped(y)
				wraps = wraps && known && y+1 < end
				hi := len(cells) - 1
				if wraps && emu.ScrollbackPadded(y) && len(cells) == width && hi >= 0 {
					hi--
				}
				if !wraps {
					for hi >= 0 && (len(cells[hi].Content) == 0 || (len(cells[hi].Content) == 1 && cells[hi].Content[0] == ' ')) {
						hi--
					}
				}
				covered := 0
				for x := 0; x <= hi; x++ {
					tc := cells[x]
					if covered > 0 {
						covered--
						if len(tc.Content) == 0 {
							continue
						}
					}
					if len(tc.Content) == 0 {
						out.WriteByte(' ')
						continue
					}
					out.Write(tc.Content)
					if tc.Width > 1 {
						covered = tc.Width - 1
					}
				}
				if wraps {
					limit := width
					if emu.ScrollbackPadded(y) {
						limit--
					}
					for x := hi + 1; x < limit; x++ {
						out.WriteByte(' ')
					}
				} else {
					out.WriteByte('\n')
				}
				return true
			})
			if out.Len() == 0 {
				b.Fatal("empty copy")
			}
		}
	})

	b.Run("append-selection", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			var out strings.Builder
			emu.AppendScrollbackSelection(&out, from, 0, end-1, -1)
			if out.Len() == 0 {
				b.Fatal("empty copy")
			}
		}
	})
}

func BenchmarkSpeedSnapshotNewClient(b *testing.B) {
	emu := speedFilledEmulator(120, 40, false)
	defer func() { _ = emu.Close() }()

	b.Run("capture-packed", func(b *testing.B) {
		var locked time.Duration
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			t0 := time.Now()
			st, finish := snapshot.CapturePacked(emu, 120, 40, snapshot.DefaultScrollback, 0)
			locked += time.Since(t0)
			finish()
			if len(st.PackedScreen) == 0 {
				b.Fatal("empty screen")
			}
		}
		b.StopTimer()
		b.ReportMetric(float64(locked)/float64(b.N)/1e3, "locked-us")
	})

	b.Run("capture", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			st := snapshot.Capture(emu, 120, 40, snapshot.DefaultScrollback, 0)
			if len(st.Screen) == 0 {
				b.Fatal("empty screen")
			}
		}
	})

	packed, finish := snapshot.CapturePacked(emu, 120, 40, snapshot.DefaultScrollback, 0)
	finish()

	b.Run("apply", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			dst := vt.NewEmulator(120, 40)
			if err := snapshot.Apply(dst, packed); err != nil {
				b.Fatal(err)
			}
			_ = dst.Close()
		}
	})

	b.Run("replay", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			out := snapshot.Replay(packed)
			if len(out) == 0 {
				b.Fatal("empty replay")
			}
		}
	})
}

func BenchmarkSpeedFullScreen60Frames(b *testing.B) {
	frames := speedFullScreenFrames(120, 40, 60)
	totalBytes := 0
	for _, f := range frames {
		totalBytes += len(f)
	}

	b.Run("write-only", func(b *testing.B) {
		emu := vt.NewEmulator(120, 40)
		defer func() { _ = emu.Close() }()
		_, _ = emu.Write([]byte("\x1b[?1049h\x1b[2J\x1b[H"))
		b.SetBytes(int64(totalBytes))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			for _, f := range frames {
				_, _ = emu.Write(f)
			}
		}
	})

	b.Run("write-and-encode", func(b *testing.B) {
		emu := vt.NewEmulator(120, 40)
		defer func() { _ = emu.Close() }()
		_, _ = emu.Write([]byte("\x1b[?1049h\x1b[2J\x1b[H"))
		tab := kcell.NewTable()
		buf := kcell.NewBuffer(120, 40, tab)
		enc := kcell.NewEncoder(kcell.DefaultCaps)
		var rm vt.RowMap
		var out []byte
		b.SetBytes(int64(totalBytes))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			for _, f := range frames {
				_, _ = emu.Write(f)
				for y := range 40 {
					row := buf.Row(y)
					if emu.RowInto(row, y, tab, &rm) {
						buf.Touch(y)
					}
				}
				cur := emu.CursorPosition()
				out = enc.Encode(out[:0], buf, kcell.Cursor{X: cur.X, Y: cur.Y, Visible: !emu.IsCursorHidden()})
			}
		}
		if len(out) == 0 {
			b.Fatal("empty encode")
		}
	})

	b.Run("render", func(b *testing.B) {
		emu := vt.NewEmulator(120, 40)
		defer func() { _ = emu.Close() }()
		_, _ = emu.Write([]byte("\x1b[?1049h\x1b[2J\x1b[H"))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			n := 0
			for _, f := range frames {
				_, _ = emu.Write(f)
				n += len(emu.Render())
			}
			if n == 0 {
				b.Fatal("empty render")
			}
		}
	})
}
