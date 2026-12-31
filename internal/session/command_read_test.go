package session

import (
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

type commandReadTerminal struct {
	vt.Terminal
	full int
}

func (e *commandReadTerminal) ScrollbackRows(from, end int, fn func(int, uv.Line) bool) {
	e.full += end - from
	e.Terminal.ScrollbackRows(from, end, fn)
}

func TestLastCommandOutputSkipsStyleDecoding(t *testing.T) {
	e := vt.NewEmulator(80, 4)
	defer func() { _ = e.Close() }()
	const line = "\x1b[31mbuild\x1b[m 界"
	_, _ = e.WriteString("\x1b]133;C\x07" + strings.Repeat(line+"\r\n", 1000) + "\x1b]133;D;0\x07")
	r := &commandReadTerminal{Terminal: e}
	got, cut, ok := LastCommandText(r, false)
	if !ok || cut || got != strings.TrimSuffix(strings.Repeat("build 界\n", 1000), "\n") {
		t.Fatalf("read %d bytes, cut=%v ok=%v", len(got), cut, ok)
	}
	if r.full != 0 {
		t.Fatalf("decoded %d full history rows for plain command output", r.full)
	}
}

func BenchmarkReadFinishedOutput(b *testing.B) {
	for _, tc := range []struct {
		name, line string
		n          int
		unwrap     bool
	}{
		{"small", "query result", 60, false},
		{"plain", "line of some build output text here", 9000, false},
		{"styled", "\x1b[32mCC\x1b[0m src/日本語.c -O2 -Wall \x1b]8;;https://example.org/file\x1b\\doc\x1b]8;;\x1b\\", 9000, false},
		{"unwrap", strings.Repeat("long line ", 10), 4000, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			e := vt.NewEmulator(80, 24)
			defer func() { _ = e.Close() }()
			e.SetScrollbackMaxLines(10000)
			_, _ = e.WriteString("\x1b]133;C\x07" + strings.Repeat(tc.line+"\r\n", tc.n) + "\x1b]133;D;0\x07")
			b.ReportAllocs()
			for b.Loop() {
				out, cut, ok := LastCommandText(e, tc.unwrap)
				if !ok || len(out) == 0 || cut != (tc.n > 100) {
					b.Fatalf("read %d bytes, cut=%v ok=%v", len(out), cut, ok)
				}
			}
		})
	}
}

func TestLastCommandOutputHistoryMatchesFullRows(t *testing.T) {
	e := vt.NewEmulator(30, 4)
	defer func() { _ = e.Close() }()
	e.SetScrollbackMaxLines(600)
	_, _ = e.WriteString(strings.Repeat("\x1b[34mblue  \x1b[m\r\n\r\n界 a\u0301  \x1b]8;;https://example.org/\x1b\\link\x1b]8;;\x1b\\\r\n", 300))
	e.PushScrollbackLine(uv.Line{{Content: "x", Width: 1}, {Content: vt.SixelMarker(1, 0, 0), Width: 1}, {Content: "y", Width: 1}})
	n := e.ScrollbackLen()
	c := vt.SemanticMarker{AbsLine: 19}
	d := vt.SemanticMarker{AbsLine: n - 1, Col: 2}
	for _, col := range []int{0, 2, 3} {
		d.Col = col
		got, cut := readTerminalLines(e, c, d)
		var want []string
		e.ScrollbackRows(c.AbsLine, n-1, func(_ int, row uv.Line) bool {
			want = append(want, strings.TrimRight(row.String(), " "))
			return true
		})
		if col > 0 {
			want = append(want, strings.TrimRight("x y"[:col], " "))
		}
		if cut || !slices.Equal(got, want) {
			t.Fatalf("history differs at column %d, got %d rows, want %d", col, len(got), len(want))
		}
	}
}

func TestLastCommandOutputKeepsWholeLinesAtLimit(t *testing.T) {
	e := vt.NewEmulator(80, 24)
	defer func() { _ = e.Close() }()
	e.SetScrollbackMaxLines(10000)
	const row = "色 abcdefghij0123456789abcdefghij0123456789"
	_, _ = e.WriteString("\x1b]133;C\x07" + strings.Repeat(row+"\r\n", 8000) + "end\r\n\x1b]133;D;0\x07")
	out, cut, ok := LastCommandText(e, false)
	want := strings.Repeat(row+"\n", (shellCommandOutputMax-len("end")-1)/(len(row)+1)) + "end"
	if !ok || !cut || out != want {
		t.Fatalf("got %d bytes, cut=%v ok=%v, want %d", len(out), cut, ok, len(want))
	}
}
