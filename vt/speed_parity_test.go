package vt_test

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func parityCorpusFiles(t *testing.T) []struct {
	name string
	data []byte
} {
	t.Helper()
	var out []struct {
		name string
		data []byte
	}
	matches, err := filepath.Glob(filepath.Join("testdata", "corpus", "*.bin"))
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
	rawPath := filepath.Join("testdata", "claude_title_ghost.raw")
	if b, err := os.ReadFile(rawPath); err == nil && len(b) > 0 {
		out = append(out, struct {
			name string
			data []byte
		}{name: "claude_title_ghost.raw", data: b})
	}
	return out
}

func parityRandomStream(seed int64, steps int) []byte {
	rng := rand.New(rand.NewSource(seed))
	var b strings.Builder
	words := [...]string{
		"hello", "world", "compile", "status=200", "path=/api/v1/items",
		"日本語", "한국어", "中文输出", "🚀", "👨‍👩‍👧‍👦", "🇺🇸", "⚠️", "cafe\u0301",
		"╭───╮", "│██░│", "╰───╯", "   ", "\t", "a\tb\tc",
	}
	for i := range steps {
		switch rng.Intn(14) {
		case 0, 1, 2:
			b.WriteString(words[rng.Intn(len(words))])
			if rng.Intn(3) == 0 {
				b.WriteByte(' ')
			}
		case 3:
			fmt.Fprintf(&b, "\x1b[3%d;4%dm", rng.Intn(8), rng.Intn(8))
		case 4:
			fmt.Fprintf(&b, "\x1b[38;5;%d;48;5;%dm", rng.Intn(256), rng.Intn(256))
		case 5:
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm",
				rng.Intn(256), rng.Intn(256), rng.Intn(256),
				rng.Intn(256), rng.Intn(256), rng.Intn(256))
		case 6:
			b.WriteString("\x1b[0m")
		case 7:
			fmt.Fprintf(&b, "\x1b[%d;%dH", 1+rng.Intn(30), 1+rng.Intn(100))
		case 8:
			b.WriteString("\x1b[K")
		case 9:
			b.WriteString("\r\n")
		case 10:
			fmt.Fprintf(&b, "\x1b]8;id=l%d;https://example.com/%d\x1b\\link%d\x1b]8;;\x1b\\", i%7, i%11, i%100)
		case 11:
			switch rng.Intn(4) {
			case 0:
				b.WriteString("\x1b]133;A\x07")
			case 1:
				b.WriteString("\x1b]133;B\x07")
			case 2:
				b.WriteString("\x1b]133;C\x07")
			case 3:
				b.WriteString("\x1b]133;D;0\x07")
			}
		case 12:
			b.WriteString(strings.Repeat("x", 15+rng.Intn(35)))
			if rng.Intn(2) == 0 {
				b.WriteString("漢")
			}
		case 13:
			switch rng.Intn(5) {
			case 0:
				b.WriteString("\x1b[1;3;4:3;58;2;200;50;80m")
			case 1:
				b.WriteString("\x1b[?2026h")
			case 2:
				b.WriteString("\x1b[?2026l")
			case 3:
				b.WriteString("\x1b[7m")
			case 4:
				b.WriteString("\x1b[27;22;23;24m")
			}
		}
	}
	return []byte(b.String())
}

func assertSnapshotParity(t *testing.T, emu *vt.Emulator, stage string) {
	t.Helper()
	w, h := emu.Width(), emu.Height()
	unpacked := snapshot.Capture(emu, w, h, 200, 0)
	packed, finish := snapshot.CapturePacked(emu, w, h, 200, 0)
	finish()
	if err := packed.CheckPacked(); err != nil {
		t.Fatalf("%s: CheckPacked failed: %v", stage, err)
	}
	cp := *packed
	if err := cp.Unpack(); err != nil {
		t.Fatalf("%s: Unpack failed: %v", stage, err)
	}
	if !reflect.DeepEqual(unpacked, &cp) {
		t.Fatalf("%s: CapturePacked+Unpack differs from Capture", stage)
	}

	restored := vt.NewEmulator(w, h)
	defer func() { _ = restored.Close() }()
	restored.SetScrollbackMaxLines(vt.DefaultScrollbackSize)
	if err := snapshot.Apply(restored, packed); err != nil {
		t.Fatalf("%s: Apply failed: %v", stage, err)
	}
	for y := range h {
		for x := range w {
			if !diffEqualCell(emu.CellAt(x, y), restored.CellAt(x, y)) {
				t.Fatalf("%s: restored cell (%d,%d) got=%+v want=%+v", stage, x, y, restored.CellAt(x, y), emu.CellAt(x, y))
			}
		}
	}
	if emu.CursorPosition() != restored.CursorPosition() {
		t.Fatalf("%s: restored cursor got=%v want=%v", stage, restored.CursorPosition(), emu.CursorPosition())
	}
	if emu.CursorPendingWrap() != restored.CursorPendingWrap() {
		t.Fatalf("%s: restored pending wrap got=%v want=%v", stage, restored.CursorPendingWrap(), emu.CursorPendingWrap())
	}
	wantSB := min(emu.ScrollbackLen(), 200)
	if restored.ScrollbackLen() != wantSB {
		t.Fatalf("%s: restored scrollback len got=%d want=%d", stage, restored.ScrollbackLen(), wantSB)
	}
	offset := emu.ScrollbackLen() - wantSB
	for i := range wantSB {
		gl := restored.ScrollbackLine(i)
		wl := emu.ScrollbackLine(offset + i)
		if len(gl) != len(wl) {
			t.Fatalf("%s: restored scrollback %d len got=%d want=%d", stage, i, len(gl), len(wl))
		}
		for x := range wl {
			if !diffEqualCell(&gl[x], &wl[x]) {
				t.Fatalf("%s: restored scrollback (%d,%d) got=%+v want=%+v", stage, i, x, gl[x], wl[x])
			}
		}
	}

	replayBytes := snapshot.Replay(packed)
	unpackedReplay := snapshot.Replay(unpacked)
	if !bytes.Equal(replayBytes, unpackedReplay) {
		t.Fatalf("%s: Replay(packed) != Replay(unpacked)", stage)
	}
}

func assertRenderAndEncodeParity(t *testing.T, fast, ref *vt.Emulator, stage string) {
	t.Helper()
	if fr, rr := fast.Render(), ref.Render(); fr != rr {
		t.Fatalf("%s: Render mismatch", stage)
	}
	w, h := ref.Width(), ref.Height()
	tab1, tab2 := kcell.NewTable(), kcell.NewTable()
	buf1, buf2 := kcell.NewBuffer(w, h, tab1), kcell.NewBuffer(w, h, tab2)
	var rm1, rm2 vt.RowMap
	for y := range h {
		if fast.RowInto(buf1.Row(y), y, tab1, &rm1) {
			buf1.Touch(y)
		}
		if ref.RowInto(buf2.Row(y), y, tab2, &rm2) {
			buf2.Touch(y)
		}
	}
	enc1, enc2 := kcell.NewEncoder(kcell.DefaultCaps), kcell.NewEncoder(kcell.DefaultCaps)
	c := ref.CursorPosition()
	cur := kcell.Cursor{X: c.X, Y: c.Y, Visible: !ref.IsCursorHidden()}
	o1 := enc1.Encode(nil, buf1, cur)
	o2 := enc2.Encode(nil, buf2, cur)
	if !bytes.Equal(o1, o2) {
		t.Fatalf("%s: Encoder output mismatch", stage)
	}
}

func assertScrollbackRowsParity(t *testing.T, fast, ref *vt.Emulator, stage string) {
	t.Helper()
	n := ref.ScrollbackLen()
	if fast.ScrollbackLen() != n {
		t.Fatalf("%s: ScrollbackLen fast=%d ref=%d", stage, fast.ScrollbackLen(), n)
	}
	rowCount := 0
	fast.ScrollbackRows(0, n, func(i int, line uv.Line) bool {
		rowCount++
		wl := ref.ScrollbackLine(i)
		if len(line) != len(wl) {
			t.Fatalf("%s: ScrollbackRows %d len got=%d want=%d", stage, i, len(line), len(wl))
		}
		for x := range wl {
			if !diffEqualCell(&line[x], &wl[x]) {
				t.Fatalf("%s: ScrollbackRows (%d,%d) got=%+v want=%+v", stage, i, x, line[x], wl[x])
			}
		}
		fp := fast.ScrollbackPadded(i)
		rp := ref.ScrollbackPadded(i)
		if fp != rp {
			t.Fatalf("%s: ScrollbackPadded %d fast=%v ref=%v", stage, i, fp, rp)
		}
		return true
	})
	if rowCount != n {
		t.Fatalf("%s: ScrollbackRows visited %d of %d", stage, rowCount, n)
	}
	if n > 0 {
		var gotSel, wantSel strings.Builder
		fast.AppendScrollbackSelection(&gotSel, 0, 0, n-1, -1)
		for y := 0; y < n; y++ {
			wraps, known := ref.ScrollbackSoftWrapped(y)
			wraps = wraps && known && y+1 < n
			padded := wraps && ref.ScrollbackPadded(y)
			extractCopyCells(&wantSel, ref.ScrollbackLine(y), wraps, padded)
		}
		if gotSel.String() != wantSel.String() {
			t.Fatalf("%s: AppendScrollbackSelection mismatch\ngot=%q\nwant=%q", stage, gotSel.String(), wantSel.String())
		}
	}
	for _, q := range []struct {
		query string
		cs    bool
	}{
		{"a", false},
		{"PASS", true},
		{"pass", false},
		{"link", true},
		{"日本語", true},
		{"NO_SUCH_PATTERN_XYZ", false},
	} {
		type hit struct{ line, s, e int }
		var got, want []hit
		fast.SearchScrollback(0, n, q.query, q.cs, func(line, s, e int) bool {
			got = append(got, hit{line, s, e})
			return true
		})
		qBytes := []byte(q.query)
		if !q.cs {
			qBytes = []byte(strings.ToLower(q.query))
		}
		pad := strings.Contains(q.query, " ")
		ref.ScrollbackText(0, n, func(idx, width int, cells []vt.TextCell) bool {
			var text []byte
			var cellOfByte []int32
			var cols []int32
			add := func(content []byte, cw, col int) {
				if cw == 0 {
					return
				}
				k := int32(len(cols))
				cols = append(cols, int32(col))
				if len(content) == 0 {
					text = append(text, ' ')
					cellOfByte = append(cellOfByte, k)
					return
				}
				s := string(content)
				if !q.cs {
					s = strings.ToLower(s)
				}
				text = append(text, s...)
				for range len(s) {
					cellOfByte = append(cellOfByte, k)
				}
			}
			for col, tc := range cells {
				add(tc.Content, tc.Width, col)
			}
			nextCol := len(cells)
			if pad {
				for ; nextCol < width; nextCol++ {
					add([]byte(" "), 1, nextCol)
				}
			}
			cols = append(cols, int32(nextCol))
			for at := 0; at <= len(text); {
				i := bytes.Index(text[at:], qBytes)
				if i < 0 {
					break
				}
				start := at + i
				stop := start + len(qBytes)
				want = append(want, hit{idx, int(cols[cellOfByte[start]]), int(cols[cellOfByte[stop-1]+1])})
				at = stop
			}
			return true
		})
		if !slices.Equal(got, want) {
			t.Fatalf("%s: SearchScrollback(%q, cs=%v) got=%v want=%v", stage, q.query, q.cs, got, want)
		}
	}
}

func TestSpeedParityCorpusAndRandom(t *testing.T) {
	for _, tc := range parityCorpusFiles(t) {
		t.Run("corpus/"+tc.name, func(t *testing.T) {
			fast := vt.NewEmulator(80, 24)
			defer func() { _ = fast.Close() }()
			ref := vt.NewReferenceEmulatorForTest(80, 24)
			defer func() { _ = ref.Close() }()
			fast.SetScrollbackMaxLines(2000)
			ref.SetScrollbackMaxLines(2000)

			for off := 0; off < len(tc.data); off += 257 {
				chunk := tc.data[off:min(off+257, len(tc.data))]
				_, _ = fast.Write(chunk)
				_, _ = ref.Write(chunk)
			}
			diffAssertEqual(t, fast, ref, tc.name+"/after-write")
			assertScrollbackRowsParity(t, fast, ref, tc.name+"/after-write")
			assertRenderAndEncodeParity(t, fast, ref, tc.name+"/after-write")
			assertSnapshotParity(t, fast, tc.name+"/after-write")

			for _, sz := range [][2]int{{45, 18}, {110, 30}, {80, 24}} {
				fast.Resize(sz[0], sz[1])
				ref.Resize(sz[0], sz[1])
				stage := fmt.Sprintf("%s/resize-%dx%d", tc.name, sz[0], sz[1])
				diffAssertEqual(t, fast, ref, stage)
				assertScrollbackRowsParity(t, fast, ref, stage)
				assertSnapshotParity(t, fast, stage)
			}
		})
	}

	for seed := int64(1); seed <= 6; seed++ {
		t.Run(fmt.Sprintf("random/seed-%d", seed), func(t *testing.T) {
			data := parityRandomStream(seed, 800)
			fast := vt.NewEmulator(100, 30)
			defer func() { _ = fast.Close() }()
			ref := vt.NewReferenceEmulatorForTest(100, 30)
			defer func() { _ = ref.Close() }()
			fast.SetScrollbackMaxLines(600)
			ref.SetScrollbackMaxLines(600)

			rng := rand.New(rand.NewSource(seed * 997))
			for off := 0; off < len(data); {
				sz := 1 + rng.Intn(193)
				end := min(off+sz, len(data))
				_, _ = fast.Write(data[off:end])
				_, _ = ref.Write(data[off:end])
				off = end
				if rng.Intn(40) == 0 {
					nw := 20 + rng.Intn(100)
					nh := 8 + rng.Intn(32)
					fast.Resize(nw, nh)
					ref.Resize(nw, nh)
				}
			}
			diffAssertEqual(t, fast, ref, fmt.Sprintf("seed-%d/final", seed))
			assertScrollbackRowsParity(t, fast, ref, fmt.Sprintf("seed-%d/final", seed))
			assertRenderAndEncodeParity(t, fast, ref, fmt.Sprintf("seed-%d/final", seed))
			assertSnapshotParity(t, fast, fmt.Sprintf("seed-%d/final", seed))
		})
	}
}

func TestSpeedParityEdges(t *testing.T) {
	edges := []struct {
		name  string
		w, h  int
		input string
	}{
		{
			name:  "wide-at-edge",
			w:     10,
			h:     6,
			input: "123456789漢あいうえお\r\nabcdefghi🚀tail\r\n",
		},
		{
			name:  "joined-emoji",
			w:     20,
			h:     6,
			input: "family 👨‍👩‍👧‍👦 flag 🇺🇸 warn ⚠️ skin 👍🏽 keycap 1️⃣ cafe\u0301\r\n",
		},
		{
			name:  "links-and-styles",
			w:     30,
			h:     8,
			input: "\x1b[38;2;10;20;30;48;2;200;210;220m\x1b]8;id=a;https://tuios.dev\x1b\\tuios link\x1b]8;;\x1b\\ \x1b]8;;https://example.com\x1b\\two\x1b]8;;\x1b\\\x1b[0m\r\n",
		},
		{
			name:  "tabs-at-edge",
			w:     16,
			h:     6,
			input: "a\tb\tc\t\td\r\n0123456789abcde\tZ\r\n\x1b[3g1\t2\x1b[1;5H\x1bH\x1b[1;1H3\t4\r\n",
		},
		{
			name:  "fullscreen-60",
			w:     120,
			h:     40,
			input: "\x1b[?1049h\x1b[2J\x1b[H" + string(bytes.Join(speedFullScreenFrames(120, 40, 5), nil)),
		},
		{
			name:  "resize-marks-history",
			w:     40,
			h:     10,
			input: string(speedHistoryPayload(300, true)),
		},
	}

	for _, tc := range edges {
		t.Run(tc.name, func(t *testing.T) {
			fast := vt.NewEmulator(tc.w, tc.h)
			defer func() { _ = fast.Close() }()
			ref := vt.NewReferenceEmulatorForTest(tc.w, tc.h)
			defer func() { _ = ref.Close() }()
			fast.SetScrollbackMaxLines(500)
			ref.SetScrollbackMaxLines(500)

			_, _ = fast.Write([]byte(tc.input))
			_, _ = ref.Write([]byte(tc.input))
			diffAssertEqual(t, fast, ref, tc.name+"/write")
			assertScrollbackRowsParity(t, fast, ref, tc.name+"/write")
			assertRenderAndEncodeParity(t, fast, ref, tc.name+"/write")
			assertSnapshotParity(t, fast, tc.name+"/write")

			for _, sz := range [][2]int{{max(tc.w/2, 1), tc.h}, {tc.w, tc.h}, {1, 1}, {tc.w, tc.h}} {
				fast.Resize(sz[0], sz[1])
				ref.Resize(sz[0], sz[1])
				stage := fmt.Sprintf("%s/resize-%dx%d", tc.name, sz[0], sz[1])
				diffAssertEqual(t, fast, ref, stage)
				assertScrollbackRowsParity(t, fast, ref, stage)
				assertSnapshotParity(t, fast, stage)
			}
		})
	}
}

func TestSpeedConcurrentReadsNoWriteRace(t *testing.T) {
	emu := speedFilledEmulator(80, 24, true)
	defer func() { _ = emu.Close() }()
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				_ = emu.ScrollbackLine((i * 197) % emu.ScrollbackLen())
			}
			emu.ScrollbackRows(0, 600, func(_ int, line uv.Line) bool {
				_ = len(line)
				return true
			})
			emu.ScrollbackText(0, 600, func(_, _ int, cells []vt.TextCell) bool {
				_ = len(cells)
				return true
			})
			var sb strings.Builder
			emu.AppendScrollbackText(&sb)
			_ = emu.String()
			_ = emu.Render()
			for y := range emu.Height() {
				for x := range emu.Width() {
					_ = emu.CellAt(x, y)
				}
			}
			var selBuf strings.Builder
			emu.AppendScrollbackSelection(&selBuf, 0, 3, min(500, emu.ScrollbackLen()-1), 25)
			emu.SearchScrollback(0, emu.ScrollbackLen(), "NO_SUCH_PATTERN_XYZ", false, func(_, _, _ int) bool {
				return true
			})
			emu.SearchScrollback(0, emu.ScrollbackLen(), "PASS", true, func(_, _, _ int) bool {
				return true
			})
			cp := emu.CopyScrollback(0, 400)
			cp.Rows(0, cp.Len(), func(_ int, line uv.Line) bool {
				_ = len(line)
				return true
			})
			st, finish := snapshot.CapturePacked(emu, emu.Width(), emu.Height(), 200, 0)
			finish()
			_ = snapshot.Replay(st)
		}()
	}
	wg.Wait()
}
