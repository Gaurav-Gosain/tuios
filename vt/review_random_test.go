package vt

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
)

type reviewReader struct{ *Emulator }

func TestReviewRandom(t *testing.T) {
	trace := os.Getenv("VT_COMPARE_TRACE") == "1"
	rng := rand.New(rand.NewSource(133008))
	e := NewEmulator(37, 9)
	defer e.Close()
	e.SetScrollbackMaxLines(99)
	var events []SemanticMarker
	e.SetCallbacks(Callbacks{SemanticMark: func(m SemanticMarker) {
		m.At = 0
		events = append(events, m)
	}})
	tokens := []string{
		"console output 012345678901234567890123456789\r\n", "x", "界",
		"\U0001f9e0", "e\u0301", "\t",
		"\r", "\n", "\r\n",
		"\x1b[2J", "\x1b[3J", "\x1b[?1049h",
		"\x1b[?1049l", "\x1b[3;4H", "\x1b[2K",
		"\x1b[1P", "\x1b[4@", "\x1b[33m",
		"\x1b[0m", "\x1b]133;A\a", "\x1b]133;B;tuios=k\a",
		"\x1b]133;C\a", "\x1b]133;D;err=+3\x1b\\", "\x1b]133;D;err=00;err=-42\a",
		"\x1b]8;id=k;https://a;b\a", "\x1b]8;;\a", "\x1b]8;id=é;url x\a",
		"\x1b]133;Bad\a", "\x1b]133;D;tuios=;tuios=x\a", "\x1b]133;B\aabc界j\tfoo\r\n\x1b]133;C\a",
		"\x1b]133;B\a" + strings.Repeat("some 界 e\u0301", 40) + "\r\n\x1b]133;C\a", "\xff\xfe",
		"\x1b]133;D;err=6666666666666666666666666666666666\a",
	}
	n := 0
	for step := 0; n < 4<<20; step++ {
		if rng.Intn(10) == 0 {
			e.Resize(5+rng.Intn(75), 2+rng.Intn(14))
		}
		if rng.Intn(80) == 0 {
			e.SetScrollbackMaxLines(10 + rng.Intn(130))
		}
		for range 12 {
			s := tokens[rng.Intn(len(tokens))]
			if rng.Intn(9) == 0 {
				b := make([]byte, 1+rng.Intn(60))
				_, _ = rng.Read(b)
				s = string(b)
			}
			n += len(s)
			for len(s) > 0 {
				l := min(len(s), 1+rng.Intn(39))
				_, _ = e.Write([]byte(s[:l]))
				s = s[l:]
			}
		}
		tail := e.TailText(20)
		var want []string
		for y := range e.Height() {
			var line strings.Builder
			for x := range e.Width() {
				if c := e.CellAt(x, y); c != nil {
					line.WriteString(CellText(c.Content))
				}
			}
			if s := strings.TrimRight(line.String(), " \t"); s != "" {
				want = append(want, s)
			}
		}
		if !slices.Equal(tail, want) {
			t.Fatalf("step %d bytes %d tail %q want %q", step, n, tail, want)
		}
		end := e.ScrollbackLen() + e.Height() - 1
		start := max(0, end-rng.Intn(20))
		col := rng.Intn(e.Width())
		cmd := extractCommandTextFrom(e, start, col, end)
		if ref := extractCommandTextFrom(reviewReader{e}, start, col, end); ref != cmd {
			t.Fatalf("step %d bytes %d got %q want %q", step, n, cmd, ref)
		}
		c := e.CellAt(rng.Intn(e.Width()), rng.Intn(e.Height()))
		if trace {
			fmt.Printf("step %d %d %q %q %#v %#v\n", step, n, tail, cmd, events, c.Link)
		}
		events = events[:0]
	}
}
