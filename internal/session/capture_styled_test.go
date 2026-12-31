package session

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"tuios.dev/vt"
)

type cellsOnlyTerminal struct{ vt.Terminal }

// TestStyledCaptureMatchesTheCellPath requires a styled capture with history
// to be the same whether the terminal writes its styled rows itself or each
// row is decoded into cells and rendered.
func TestStyledCaptureMatchesTheCellPath(t *testing.T) {
	inputs := []string{
		"plain line",
		"\x1b[31mred\x1b[0m and \x1b[1;44mbold on blue   \x1b[0m tail   ",
		"wide 日本語 text and 👍🏽 and 🇯🇵",
		"\x1b]8;id=a;http://x.y\x1b\\link \x1b[4:3;58;2;1;2;3mcurly\x1b]8;;\x1b\\ after\x1b[0m",
		"\x1b[44m          \x1b[0m",
		"",
		"\x1b[31ma\x1b[38;5;1mb\x1b[38;2;1;2;3mc\x1b[7md\x1b[27me\x1b[0m",
	}
	for _, width := range []int{7, 40, 80} {
		term := vt.NewWithScrollback(width, 4, 60)
		for round := range 12 {
			for _, in := range inputs {
				_, _ = fmt.Fprintf(term, "%d %s\r\n", round, in)
			}
		}
		if term.ScrollbackLen() == 0 {
			t.Fatal("nothing reached the scrollback")
		}
		direct, cells := &PTY{terminal: term}, &PTY{terminal: cellsOnlyTerminal{term}}
		for _, unwrap := range []bool{false, true} {
			got, _ := direct.CaptureContentMeta(true, true, unwrap)
			want, _ := cells.CaptureContentMeta(true, true, unwrap)
			if got != want {
				t.Fatalf("width %d unwrap %v:\n got %q\nwant %q", width, unwrap, got, want)
			}
		}
	}
}

// TestCommandCaptureWithoutMarksReadsNoRows keeps capture-pane --commands from
// reading the whole history only to find that no shell command is marked. Its
// caller reads the history itself then.
func TestCommandCaptureWithoutMarksReadsNoRows(t *testing.T) {
	term := vt.NewWithScrollback(40, 4, 60)
	_, _ = term.Write([]byte(strings.Repeat("\x1b[32mline\x1b[0m\r\n", 30) + "\x1b]133;A\x07$ "))
	p := &PTY{terminal: term}
	if rows, blocks, n, meta := p.captureCommandRows(true, 3); n != 0 || rows != nil || blocks != nil || meta.HistoryRows != term.ScrollbackLen() {
		t.Fatalf("no command ran: rows %d, blocks %d, available %d, history %d", len(rows), len(blocks), n, meta.HistoryRows)
	}
	_, _ = term.Write([]byte("ls\r\n\x1b]133;C\x07out\r\n\x1b]133;D;0\x07"))
	if rows, blocks, n, _ := p.captureCommandRows(true, 3); n != 1 || len(blocks) != 1 || len(rows) == 0 {
		t.Fatalf("one command ran: rows %d, blocks %d, available %d", len(rows), len(blocks), n)
	}
}

func randomPane(rng *rand.Rand) *PTY {
	term := vt.NewWithScrollback(3+rng.Intn(40), 1+rng.Intn(12), 1+rng.Intn(400))
	words := []string{
		"word ", "  ", "日本語", "👍🏽", "\x1b[31mred", "\x1b[0m", "\x1b[1;44m", "\x1b[38;5;200mx", "\x1b]8;;http://x.y\x1b\\link\x1b]8;;\x1b\\",
		"a-long-path/that/wraps/over/the/edge", "\t", "\x1b[44m   \x1b[0m", "\x1b[7m \x1b[0m",
	}
	for range rng.Intn(300) {
		switch rng.Intn(14) {
		case 0:
			_, _ = term.Write([]byte(strings.Repeat("\r\n", rng.Intn(30))))
		case 1:
			_, _ = term.Write([]byte("\x1b]133;D;0\x07\x1b]133;A\x07$ \x1b]133;B\x07cmd\r\n\x1b]133;C\x07"))
		case 2:
			_, _ = term.Write([]byte("\x1b[2J\x1b[H"))
		}
		for range rng.Intn(9) {
			_, _ = term.Write([]byte(words[rng.Intn(len(words))]))
		}
		_, _ = term.Write([]byte("\r\n"))
	}
	switch rng.Intn(6) {
	case 0:
		_, _ = term.Write([]byte("\x1b[?1049h\x1b[Halt screen text that wraps over the edge"))
	case 1:
		term.Resize(3+rng.Intn(40), 1+rng.Intn(12))
	case 2:
		_, _ = term.Write([]byte(strings.Repeat("\r\n", 2+rng.Intn(80))))
	}
	return &PTY{terminal: term}
}

// TestLastLinesCaptureMatchesTheFullOne asks random panes for their last lines
// and requires the content and the omitted count that the whole history gives
// when it is captured first and cut after.
func TestLastLinesCaptureMatchesTheFullOne(t *testing.T) {
	cut := 0
	for seed := range 600 {
		rng := rand.New(rand.NewSource(int64(seed)))
		p := randomPane(rng)
		for _, lines := range []int{1, 2, 3 + rng.Intn(20), 50, 300, math.MaxInt} {
			for flags := range 8 {
				ansi, unwrap, trim := flags&1 != 0, flags&2 != 0, flags&4 != 0
				want, wantMeta := p.CaptureContentMeta(true, ansi, unwrap)
				if trim {
					want = trimCapture(want)
				}
				wantOmitted := max(captureLineCount(want)-lines, 0)
				want = sliceCaptureLines(want, 0, 0, lines)
				got, omitted, meta := p.captureLast(ansi, unwrap, trim, lines)
				if got != want || omitted != wantOmitted || meta != wantMeta {
					t.Fatalf("seed %d lines %d ansi %v unwrap %v trim %v: omitted %d, want %d\n got %q\nwant %q",
						seed, lines, ansi, unwrap, trim, omitted, wantOmitted, got, want)
				}
				cut += omitted
			}
		}
	}
	if cut == 0 {
		t.Fatal("no capture left a line out")
	}
}

type wrapCounter struct {
	vt.Terminal
	asked int
}

func (w *wrapCounter) ScrollbackSoftWrapped(row int) (wrapped, known bool) {
	w.asked++
	return w.Terminal.ScrollbackSoftWrapped(row)
}

// TestLastLineAsksNoOmittedRow captures one line under a long history. The
// rows above it are only counted, whatever their number.
func TestLastLineAsksNoOmittedRow(t *testing.T) {
	term := &wrapCounter{Terminal: vt.NewWithScrollback(40, 4, 20000)}
	_, _ = term.Write([]byte(strings.Repeat("row\r\n", 10000) + "last"))
	p := &PTY{terminal: term}
	content, omitted, _ := p.captureLast(false, false, false, 1)
	if strings.TrimSpace(content) != "last" || omitted != 10000 {
		t.Fatalf("got %q with %d lines left out", content, omitted)
	}
	if term.asked != 0 {
		t.Errorf("the capture asked %d times if a row wraps, want 0", term.asked)
	}
}

// TestCommandCaptureMatchesTheFullOne is the same check for the last commands.
func TestCommandCaptureMatchesTheFullOne(t *testing.T) {
	found := 0
	for seed := range 600 {
		rng := rand.New(rand.NewSource(int64(seed)))
		p := randomPane(rng)
		if p.terminal.IsAltScreen() {
			continue
		}
		for _, ansi := range []bool{false, true} {
			for _, count := range []int{1, 3, 1000} {
				full, _ := p.CaptureContentMeta(true, ansi, false)
				rows := contentRows(full)
				blocks := commandBlocks(p.terminal.SemanticMarkers().Markers(), len(rows))
				gotRows, gotBlocks, available, _ := p.captureCommandRows(ansi, count)
				if available != len(blocks) {
					t.Fatalf("seed %d: %d commands available, want %d", seed, available, len(blocks))
				}
				if available == 0 {
					continue
				}
				found++
				want, wantOmitted, wantList := captureCommands(rows, blocks[max(len(blocks)-count, 0):], 40)
				got, omitted, list := captureCommands(gotRows, gotBlocks, 40)
				if got != want || omitted != wantOmitted || !reflect.DeepEqual(list, wantList) {
					t.Fatalf("seed %d ansi %v count %d: omitted %d, want %d\n got %q\nwant %q", seed, ansi, count, omitted, wantOmitted, got, want)
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("no pane had a command")
	}
}

func BenchmarkCaptureLast50(b *testing.B) {
	term := vt.NewWithScrollback(150, 40, 10000)
	for i := range 11000 {
		_, _ = fmt.Fprintf(term, "\x1b[3%dm%d\x1b[0m src/internal/session/file_%d.go:42: compiled package ok\r\n", i%8, i, i)
	}
	p := &PTY{terminal: term}
	for name, f := range map[string][2]bool{"plain": {}, "ansi": {true, false}, "unwrap": {false, true}} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p.captureLast(f[0], f[1], false, 50)
			}
		})
	}
}
