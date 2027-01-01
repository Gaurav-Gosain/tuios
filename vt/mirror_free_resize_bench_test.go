package vt

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func coloredFullWidthScreen(cols, rows int) []byte {
	var b bytes.Buffer
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[38;5;%d;48;5;236m", y+1, 30+(y%200))
		line := fmt.Sprintf("row %02d  status=running  latency=12ms  ", y)
		b.WriteString(line)
		b.WriteString(strings.Repeat(" ", max(0, cols-len(line))))
		b.WriteString("\x1b[0m")
	}
	return b.Bytes()
}

func coloredEmojiCombiningPayload(rows int) []byte {
	var b bytes.Buffer
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[38;5;%d;48;5;235m[%02d] \u26a0\ufe0f  re\u0301sume\u0301 check \u2705  item-%02d\x1b[0m\r\n", 40+(y%180), y, y)
	}
	return b.Bytes()
}

func TestPaneLiveHeapAfterResize(t *testing.T) {
	const (
		nPanes = 20
		cols   = 200
		rows   = 55
	)
	screenData := append([]byte("\x1b[?1049h"), coloredFullWidthScreen(cols, rows)...)

	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	before := heap()
	panes := make([]*Emulator, nPanes)
	for i := range panes {
		e := NewEmulator(cols, rows)
		_, _ = e.Write(screenData)
		e.Resize(cols-25, rows)
		panes[i] = e
	}
	defer func() {
		for _, e := range panes {
			_ = e.Close()
		}
	}()

	kib := (int64(heap()) - int64(before)) / 1024
	t.Logf("20 colored panes on alternate screens after resize: %d KiB total, %d KiB per pane", kib, kib/nPanes)
	runtime.KeepAlive(panes)
}

func BenchmarkResizeAltScreenColoredTUI(b *testing.B) {
	const cols, rows = 200, 55
	data := append([]byte("\x1b[?1049h"), coloredFullWidthScreen(cols, rows)...)
	e := NewEmulator(cols, rows)
	defer func() { _ = e.Close() }()
	_, _ = e.Write(data)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		e.Resize(cols-1+i%2, rows)
	}
}

func BenchmarkResizeColoredTUI(b *testing.B) {
	const cols, rows = 200, 55
	data := coloredFullWidthScreen(cols, rows)
	e := NewEmulator(cols, rows)
	defer func() { _ = e.Close() }()
	_, _ = e.Write(data)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		e.Resize(cols-1+i%2, rows)
	}
}

func BenchmarkResizePlainTUI(b *testing.B) {
	const cols, rows = 200, 55
	var buf bytes.Buffer
	line := strings.Repeat("a", cols)
	for y := range rows {
		fmt.Fprintf(&buf, "\x1b[%d;1H%s", y+1, line)
	}
	e := NewEmulator(cols, rows)
	defer func() { _ = e.Close() }()
	_, _ = e.Write(buf.Bytes())
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		e.Resize(cols-1+i%2, rows)
	}
}

func BenchmarkMarginScrollColored(b *testing.B) {
	const cols, rows = 200, 55
	data := coloredFullWidthScreen(cols, rows)
	e := NewEmulator(cols, rows)
	defer func() { _ = e.Close() }()
	_, _ = e.Write(data)
	_, _ = e.Write([]byte("\x1b[?69h\x1b[20;180s\x1b[1;55r\x1b[1;20H"))
	scrollUp := []byte("\x1b[1M")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _ = e.Write(scrollUp)
	}
}

func TestMirrorFreeWideEdgeMarginsAndCombiningParity(t *testing.T) {
	t.Run("alt-screen-edge-wide-rune-blanked-without-mirrors", func(t *testing.T) {
		e := NewEmulator(6, 2)
		defer func() { _ = e.Close() }()
		_, _ = e.Write([]byte("\x1b[?1049h\x1b[38;5;75;48;5;236mabcd界\x1b[0m"))
		e.Resize(5, 2)
		for y := range 2 {
			if e.scr.buf.rows[y].mirror != nil {
				t.Fatalf("row %d allocated mirror during resize", y)
			}
		}
		var got [5]string
		for x := range 5 {
			var c uv.Cell
			e.CellInto(x, 0, &c)
			got[x] = c.Content
		}
		if got[0] != "a" || got[3] != "d" || got[4] != " " {
			t.Fatalf("cut wide rune at right edge not blanked: got %q", got)
		}
	})

	t.Run("margin-scroll-cuts-straddling-wide-rune-without-mirrors", func(t *testing.T) {
		e := NewEmulator(10, 3)
		defer func() { _ = e.Close() }()
		_, _ = e.Write([]byte("\x1b[38;5;75;48;5;236m01界45界89\x1b[0m\r\n\x1b[38;5;75;48;5;236mabcdefghij\x1b[0m"))
		_, _ = e.Write([]byte("\x1b[?69h\x1b[4;7s\x1b[1;3r\x1b[1;4H\x1b[1M"))
		for y := range 3 {
			if e.scr.buf.rows[y].mirror != nil {
				t.Fatalf("row %d allocated mirror during margin scroll", y)
			}
		}
		var leftLead, marginFirst, rightLead, rightCont uv.Cell
		e.CellInto(2, 0, &leftLead)
		e.CellInto(3, 0, &marginFirst)
		e.CellInto(6, 0, &rightLead)
		e.CellInto(7, 0, &rightCont)
		if leftLead.Width != 1 || leftLead.Content != " " {
			t.Fatalf("left straddling wide lead not blanked: %+v", leftLead)
		}
		if marginFirst.Content != "d" {
			t.Fatalf("margin cell overwritten unexpectedly: %+v", marginFirst)
		}
		if rightLead.Content != "g" {
			t.Fatalf("right margin cell mismatch: %+v", rightLead)
		}
		if rightCont.Width != 1 || rightCont.Content != " " {
			t.Fatalf("orphaned right continuation not blanked: %+v", rightCont)
		}
	})

	t.Run("combining-zero-width-attaches-without-mirrors", func(t *testing.T) {
		e := NewEmulator(20, 2)
		defer func() { _ = e.Close() }()
		_, _ = e.Write([]byte("\x1b[38;5;75;48;5;236me"))
		_, _ = e.Write([]byte("\x1b[1;2H\u0301"))
		if e.scr.buf.rows[0].mirror != nil {
			t.Fatal("row 0 allocated mirror during attachZeroWidth")
		}
		var c uv.Cell
		e.CellInto(0, 0, &c)
		if c.Content != "e\u0301" || c.Width != 1 {
			t.Fatalf("combined cell = %+v, want e+combining acute", c)
		}
	})
}

func BenchmarkCombiningEmojiColored(b *testing.B) {
	const cols, rows = 200, 55
	payload := coloredEmojiCombiningPayload(rows)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		e := NewEmulator(cols, rows)
		_, _ = e.Write(payload)
		_ = e.Close()
	}
}
