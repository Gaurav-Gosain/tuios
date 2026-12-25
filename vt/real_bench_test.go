package vt_test

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"

	kcell "tuios.dev/cell"
	"tuios.dev/vt"
)

func buildLogPayload(lines int) ([]byte, int) {
	var b strings.Builder
	cells := 0
	msgs := [...]string{
		"ok  \tgithub.com/example/tuios/internal/session\t0.142s",
		"ok  \tgithub.com/example/tuios/vt\t0.089s",
		"=== RUN   TestEmulatorScrollbackReflow/width-narrow-120",
		"--- PASS: TestEmulatorScrollbackReflow/width-narrow-120 (0.00s)",
		"\x1b[32mPASS\x1b[0m  compiling tuios.dev/cell/encode.go -> .build/cell.a (14ms)",
		"\x1b[33mWARN\x1b[0m  unused variable in internal/app/pane_cells.go:312:9",
	}
	for i := range lines {
		m := msgs[i%len(msgs)]
		fmt.Fprintf(&b, "[%05d] %s\r\n", i, m)
		cells += 8 + len(m)
	}
	return []byte(b.String()), cells
}

func coloredDiffPayload(hunks int) ([]byte, int) {
	var b strings.Builder
	cells := 0
	for i := range hunks {
		hdr := fmt.Sprintf("@@ -%d,12 +%d,14 @@ func (e *Emulator) Write(p []byte) (int, error)", i*20+1, i*20+1)
		b.WriteString("\x1b[36m")
		b.WriteString(hdr)
		b.WriteString("\x1b[m\r\n")
		cells += len(hdr)
		ctx := " \tfor i := 0; i < len(p); i++ {"
		b.WriteString(ctx)
		b.WriteString("\r\n")
		cells += len(ctx)
		del := "-\t\te.parser.Advance(p[i])"
		b.WriteString("\x1b[31m")
		b.WriteString(del)
		b.WriteString("\x1b[m\r\n")
		cells += len(del)
		add1 := "+\t\tif n := scanASCII(p[i:]); n > 0 {"
		b.WriteString("\x1b[32m")
		b.WriteString(add1)
		b.WriteString("\x1b[m\r\n")
		cells += len(add1)
		add2 := "+\t\t\te.printASCIIRun(p[i : i+n])"
		b.WriteString("\x1b[1;32m")
		b.WriteString(add2)
		b.WriteString("\x1b[0m\r\n")
		cells += len(add2)
		add3 := "+\t\t}"
		b.WriteString("\x1b[32m")
		b.WriteString(add3)
		b.WriteString("\x1b[m\r\n")
		cells += len(add3)
	}
	return []byte(b.String()), cells
}

func fullScreenScrollPayload(cols, rows, lines int) ([]byte, int) {
	var b strings.Builder
	cells := 0
	fmt.Fprintf(&b, "\x1b[2;%dr\x1b[%d;1H", rows-1, rows-1)
	for i := range lines {
		line := fmt.Sprintf(" %06d | worker-%02d | GET /v1/streams/%04d 200 OK 1.4ms", i, i%16, i%9999)
		b.WriteString("\r\n")
		b.WriteString(line)
		cells += len(line)
		if i%8 == 0 {
			status := fmt.Sprintf(" status: line %06d/%06d  mem 42MB ", i, lines)
			fmt.Fprintf(&b, "\x1b7\x1b[%d;1H\x1b[7m%s\x1b[0m\x1b[K\x1b8", rows, status)
			cells += len(status)
		}
	}
	return []byte(b.String()), cells
}

func wideAndEmojiPayload(lines int) ([]byte, int) {
	var b strings.Builder
	cells := 0
	samples := [...]struct {
		text  string
		cells int
	}{
		{"日本語のターミナル出力テスト 漢字とカタカナ 1234", 41},
		{"한국어 터미널 렌더링 성능 벤치마크 테스트", 37},
		{"╭──────────────╮ │ ⠋ ⠙ ⠹ ⠸ ⠼ ⠴ │ ╰──────────────╯", 49},
		{"deploy 🚀 status ✅ warn ⚠️  family 👨‍👩‍👧‍👦 flag 🇺🇸 cafe\u0301", 49},
		{"\x1b[38;5;114m日本語\x1b[0m \x1b[38;2;255;180;50m🔥\x1b[0m mixed ASCII & 中文输出", 32},
	}
	for i := range lines {
		s := samples[i%len(samples)]
		b.WriteString(s.text)
		b.WriteString("\r\n")
		cells += s.cells
	}
	return []byte(b.String()), cells
}

func styleChurnPayload(cols, rows, frames int) ([]byte, int) {
	var b strings.Builder
	cells := 0
	tokens := [...]string{
		"\x1b[38;2;198;120;221mfunc\x1b[0m ",
		"\x1b[38;2;97;175;239mparseCell\x1b[0m(",
		"\x1b[38;2;224;108;117mbuf\x1b[0m ",
		"\x1b[38;2;229;192;123m[]byte\x1b[0m, ",
		"\x1b[38;2;152;195;121m\"utf8\"\x1b[0m, ",
		"\x1b[1;38;2;209;154;102;48;2;40;44;52m0x7f\x1b[0m)",
	}
	tokCells := [...]int{5, 10, 4, 8, 8, 5}
	for range frames {
		b.WriteString("\x1b[H")
		for y := range rows {
			col := 0
			for k := 0; col+12 < cols; k++ {
				idx := (y + k) % len(tokens)
				b.WriteString(tokens[idx])
				col += tokCells[idx]
				cells += tokCells[idx]
			}
			if y < rows-1 {
				b.WriteString("\r\n")
			}
		}
	}
	return []byte(b.String()), cells
}

func feedChunked(emu *vt.Emulator, data []byte, chunk int) {
	for off := 0; off < len(data); off += chunk {
		end := min(off+chunk, len(data))
		_, _ = emu.Write(data[off:end])
	}
}

// BenchmarkRealBuildLog measures throughput and cost per cell on a realistic build log.
func BenchmarkRealBuildLog(b *testing.B) {
	data, cells := buildLogPayload(500)
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealColoredDiff measures throughput and cost per cell on a colorized git diff.
func BenchmarkRealColoredDiff(b *testing.B) {
	data, cells := coloredDiffPayload(150)
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealFullScreenScroll measures an alt-screen program scrolling within DECSTBM margins.
func BenchmarkRealFullScreenScroll(b *testing.B) {
	data, cells := fullScreenScrollPayload(207, 55, 400)
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	_, _ = emu.Write([]byte("\x1b[?1049h\x1b[2J\x1b[H"))
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealWideAndEmoji measures CJK, box-drawing symbols, combining marks and emoji.
func BenchmarkRealWideAndEmoji(b *testing.B) {
	data, cells := wideAndEmojiPayload(400)
	emu := vt.NewEmulator(120, 40)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealStyleChurn measures truecolor syntax-highlighted output with frequent SGR changes.
func BenchmarkRealStyleChurn(b *testing.B) {
	data, cells := styleChurnPayload(207, 55, 6)
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealScrollback10k measures filling 10,000 lines of scrollback and resident bytes per cell.
func BenchmarkRealScrollback10k(b *testing.B) {
	data, cells := buildLogPayload(10055)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	var heldBytes float64
	b.ResetTimer()
	for b.Loop() {
		emu := vt.NewEmulator(120, 40)
		emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
		feedChunked(emu, data, 32*1024)
		if heldBytes == 0 {
			b.StopTimer()
			runtime.GC()
			var m1 runtime.MemStats
			runtime.ReadMemStats(&m1)
			keep := emu
			emu = nil
			_ = keep.ScrollbackLen()
			runtime.KeepAlive(keep)
			heldBytes = float64(m1.HeapAlloc)
			_ = keep.Close()
			b.StartTimer()
		} else {
			_ = emu.Close()
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealMemoryBytesPerCell measures live heap bytes per cell for active grids and 10k scrollback.
func BenchmarkRealMemoryBytesPerCell(b *testing.B) {
	b.Run("grid-207x55", func(b *testing.B) {
		data, _ := styleChurnPayload(207, 55, 1)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		const count = 32
		emus := make([]*vt.Emulator, count)
		for i := range emus {
			emus[i] = vt.NewEmulator(207, 55)
			_, _ = emus[i].Write(data)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		diff := int64(after.HeapAlloc) - int64(before.HeapAlloc)
		if diff < 0 {
			diff = 0
		}
		bpc := float64(diff) / float64(count*207*55)
		b.ResetTimer()
		for b.Loop() {
			_ = emus[0].Width()
		}
		b.ReportMetric(bpc, "mem-B/cell")
		for _, e := range emus {
			_ = e.Close()
		}
	})

	b.Run("scrollback-10k-colored", func(b *testing.B) {
		data, _ := buildLogPayload(10055)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		const count = 8
		emus := make([]*vt.Emulator, count)
		for i := range emus {
			emus[i] = vt.NewEmulator(120, 40)
			emus[i].SetScrollbackMaxLines(vt.DefaultScrollbackSize)
			feedChunked(emus[i], data, 32*1024)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		diff := int64(after.HeapAlloc) - int64(before.HeapAlloc)
		if diff < 0 {
			diff = 0
		}
		bpc := float64(diff) / float64(count*10000*120)
		b.ResetTimer()
		for b.Loop() {
			_ = emus[0].ScrollbackLen()
		}
		b.ReportMetric(bpc, "mem-B/cell")
		for _, e := range emus {
			_ = e.Close()
		}
	})
}

// BenchmarkRealResizeLongHistory measures width and height resize with 10,000 lines of wrapped history.
func BenchmarkRealResizeLongHistory(b *testing.B) {
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	var sb strings.Builder
	for i := range 5200 {
		fmt.Fprintf(&sb, "\x1b[3%dm%06d\x1b[m %s\r\n", i%7+1, i, strings.Repeat("compiling module worker ", 11))
	}
	feedChunked(emu, []byte(sb.String()), 32*1024)
	sizes := [][2]int{{120, 40}, {160, 50}, {207, 55}, {100, 35}}
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		sz := sizes[i%len(sizes)]
		emu.Resize(sz[0], sz[1])
		i++
	}
}

// BenchmarkRealSearch measures scanning 10,000 lines of scrollback for a query.
func BenchmarkRealSearch(b *testing.B) {
	emu := vt.NewEmulator(120, 40)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	data, cells := buildLogPayload(10055)
	feedChunked(emu, data, 32*1024)
	needle := []byte("NO_SUCH_PATTERN_XYZ")

	b.Run("scrollback-text", func(b *testing.B) {
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		var lineBuf []byte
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
		b.StopTimer()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
	})

	b.Run("append-text", func(b *testing.B) {
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			var out strings.Builder
			emu.AppendScrollbackText(&out)
			if strings.Contains(out.String(), "NO_SUCH_PATTERN_XYZ") {
				b.Fatal("unexpected hit")
			}
		}
		b.StopTimer()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
	})
}

// BenchmarkRealFlood measures sustained high-volume output (4 MB per iter, 32 KB chunks).
func BenchmarkRealFlood(b *testing.B) {
	unit, unitCells := buildLogPayload(256)
	const repeats = 200
	data := bytes.Repeat(unit, repeats)
	cells := unitCells * repeats
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		feedChunked(emu, data, 32*1024)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
}

// BenchmarkRealFlood500MB measures a pane that prints 500 MB of realistic output.
func BenchmarkRealFlood500MB(b *testing.B) {
	unit, unitCells := buildLogPayload(512)
	const targetBytes = 500 * 1024 * 1024
	repeats := targetBytes / len(unit)
	totalBytes := int64(repeats) * int64(len(unit))
	totalCells := int64(repeats) * int64(unitCells)
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	emu.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	b.SetBytes(totalBytes)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for range repeats {
			feedChunked(emu, unit, 32*1024)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(int64(b.N)*totalCells), "ns/cell")
}

// BenchmarkRealPipelineRowIntoEncode measures copying the screen via RowInto and encoding ANSI output.
func BenchmarkRealPipelineRowIntoEncode(b *testing.B) {
	data, _ := styleChurnPayload(207, 55, 1)
	emu := vt.NewEmulator(207, 55)
	defer func() { _ = emu.Close() }()
	_, _ = emu.Write(data)
	tab := kcell.NewTable()
	buf := kcell.NewBuffer(207, 55, tab)
	enc := kcell.NewEncoder(kcell.DefaultCaps)
	var rm vt.RowMap
	var out []byte
	cells := 207 * 55
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for y := range 55 {
			row := buf.Row(y)
			if emu.RowInto(row, y, tab, &rm) {
				buf.Touch(y)
			}
		}
		enc.Invalidate()
		out = enc.Encode(out[:0], buf, kcell.Cursor{X: 0, Y: 0, Visible: true})
	}
	b.StopTimer()
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cells), "ns/cell")
	b.ReportMetric(float64(len(out)), "out-B/frame")
}
