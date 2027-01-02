package vt

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestFastWidthAndCombiningRulesExhaustive(t *testing.T) {
	joiner := string(rune(0x200d))
	beforeNoJoin := []string{
		"a", " ", "é", "я", "世", "👨", "क", "가", "각",
		string(rune(0x1f1e6)), "e" + string(rune(0x301)), "ก", "─", "✓",
	}
	beforeWithZWJ := append(append([]string(nil), beforeNoJoin...), "👨"+joiner, "क्"+joiner)
	after := []string{"a", " ", "é", "я", "世", "👩", "─", "✓", "🚀"}

	for r := rune(0x80); r <= 0x10FFFF; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		sw := fastStandaloneWidth(r)
		ew := fastWidthAfterNoJoin(r)
		if sw == 0 && ew == 0 {
			continue
		}
		s := string(r)
		cl, cw := firstPrintCluster([]byte(s))
		if string(cl) != s || cw != ew {
			t.Fatalf("U+%04X: fastWidthAfterNoJoin=%d, firstPrintCluster=(%q,%d)", r, ew, cl, cw)
		}
		if sw > 0 {
			if sw != ew {
				t.Fatalf("U+%04X: fastStandaloneWidth=%d != fastWidthAfterNoJoin=%d", r, sw, ew)
			}
			for _, b := range beforeWithZWJ {
				if c, _ := ansi.FirstGraphemeCluster(b+s, ansi.GraphemeWidth); len(c) > len(b) {
					t.Fatalf("U+%04X in fastStandaloneWidth joins %q before it", r, b)
				}
			}
		} else {
			for _, b := range beforeNoJoin {
				if c, _ := ansi.FirstGraphemeCluster(b+s, ansi.GraphemeWidth); len(c) > len(b) {
					t.Fatalf("U+%04X in fastWidthAfterNoJoin joins %q before it", r, b)
				}
			}
		}
		for _, a := range after {
			if c, w := ansi.FirstGraphemeCluster(s+a, ansi.GraphemeWidth); c != s || w != ew {
				t.Fatalf("U+%04X followed by %q: got (%q,%d), want (%q,%d)", r, a, c, w, s, ew)
			}
		}
	}

	bases := []string{"a", "e", " ", "é", "日", "한", "✓", "😀", "e\u0301"}
	for _, base := range bases {
		_, bw := ansi.FirstGraphemeCluster(base, ansi.GraphemeWidth)
		for r := rune(0x0300); r <= 0x036F; r++ {
			s := base + string(r)
			c, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
			if c != s || w != bw {
				t.Fatalf("base %q + U+%04X: got (%q,%d), want (%q,%d)", base, r, c, w, s, bw)
			}
		}
	}
}

func assertEmulatorsIdentical(t *testing.T, label string, got, want *Emulator) {
	t.Helper()
	w, h := want.Width(), want.Height()
	for y := range h {
		gw, _ := got.RowSoftWrapped(y)
		ww, _ := want.RowSoftWrapped(y)
		if gw != ww {
			t.Fatalf("%s: row %d soft-wrap got=%v want=%v", label, y, gw, ww)
		}
		if got.RowPadded(y) != want.RowPadded(y) {
			t.Fatalf("%s: row %d padded got=%v want=%v", label, y, got.RowPadded(y), want.RowPadded(y))
		}
		for x := range w {
			gc, wc := got.CellAt(x, y), want.CellAt(x, y)
			if gc.Content != wc.Content || gc.Width != wc.Width || !gc.Style.Equal(&wc.Style) || gc.Link != wc.Link {
				t.Fatalf("%s: screen (%d,%d) got=(%q w=%d st=%+v) want=(%q w=%d st=%+v)",
					label, x, y, gc.Content, gc.Width, gc.Style, wc.Content, wc.Width, wc.Style)
			}
		}
	}
	if got.CursorPosition() != want.CursorPosition() {
		t.Fatalf("%s: cursor got=%v want=%v", label, got.CursorPosition(), want.CursorPosition())
	}
	if got.CursorPendingWrap() != want.CursorPendingWrap() {
		t.Fatalf("%s: pendingWrap got=%v want=%v", label, got.CursorPendingWrap(), want.CursorPendingWrap())
	}
	gp, gl := got.CursorPen()
	wp, wl := want.CursorPen()
	if !gp.Equal(&wp) || gl != wl {
		t.Fatalf("%s: pen got=(%+v,%+v) want=(%+v,%+v)", label, gp, gl, wp, wl)
	}
	if got.LastPrinted() != want.LastPrinted() {
		t.Fatalf("%s: LastPrinted got=%q want=%q", label, got.LastPrinted(), want.LastPrinted())
	}
	if got.ScrollbackLen() != want.ScrollbackLen() {
		t.Fatalf("%s: ScrollbackLen got=%d want=%d", label, got.ScrollbackLen(), want.ScrollbackLen())
	}
	if got.HistoryDropped() != want.HistoryDropped() {
		t.Fatalf("%s: HistoryDropped got=%d want=%d", label, got.HistoryDropped(), want.HistoryDropped())
	}
	for i := range want.ScrollbackLen() {
		gw, _ := got.ScrollbackSoftWrapped(i)
		ww, _ := want.ScrollbackSoftWrapped(i)
		if gw != ww {
			t.Fatalf("%s: scrollback %d soft-wrap got=%v want=%v", label, i, gw, ww)
		}
		if got.ScrollbackPadded(i) != want.ScrollbackPadded(i) {
			t.Fatalf("%s: scrollback %d padded got=%v want=%v", label, i, got.ScrollbackPadded(i), want.ScrollbackPadded(i))
		}
		gLine, wLine := got.ScrollbackLine(i), want.ScrollbackLine(i)
		if len(gLine) != len(wLine) {
			t.Fatalf("%s: scrollback %d len got=%d want=%d", label, i, len(gLine), len(wLine))
		}
		for x := range wLine {
			gc, wc := &gLine[x], &wLine[x]
			if gc.Content != wc.Content || gc.Width != wc.Width || !gc.Style.Equal(&wc.Style) || gc.Link != wc.Link {
				t.Fatalf("%s: scrollback (%d,%d) got=(%q w=%d st=%+v) want=(%q w=%d st=%+v)",
					label, i, x, gc.Content, gc.Width, gc.Style, wc.Content, wc.Width, wc.Style)
			}
		}
	}
}

func TestWriteFastPathsRandomMillionsParity(t *testing.T) {
	tokens := []string{
		"a", "e", "hello ", "world", "   ", "\t", "\n", "\r\n", "\r",
		"é", "ö", "héllo wörld ", "✓", "✓ ", "─", "╭─╮", "⠋",
		"日", "日本語", "한글", "Ａ",
		"😀", "🚀", "🔥", "🎉", "👩", "👨",
		"👨‍👩‍👧‍👦", "👩‍💻", "👍🏽", "🇺🇸", "❤️", "❤︎", "⚠️", "✅", "1️⃣",
		"\u0301", "\u0300", "\u0308", "\u0302\u0303", "e\u0301", "a\u0301\u0308", "日\u0301",
		"\u200d", "\ufe0f", "\ufe0e", "\u200b", "\U0001f3fd", "\u11a8",
		"\U0010EEEE\u0305",
		"\x1b[0m", "\x1b[m", "\x1b[1;32m", "\x1b[31m", "\x1b[1;38;5;208m",
		"\x1b[38;2;10;20;30m", "\x1b[48;2;40;50;60m", "\x1b[38;2;41m", "\x1b[7m", "\x1b[?7l", "\x1b[?7h",
		"\x80", "\xbf", "\xc0\xaf", "\xc1\xbf", "\xe0\x80\xaf", "\xed\xa0\x80", "\xf0\x80\x80\xaf", "\xf4\x90\x80\x80", "\xff",
		"\xe2\x9c", "\xf0\x9f\x9a",
	}

	configs := []struct {
		name       string
		cols, rows int
		maxSB      int
		targetLen  int
		mode       int
	}{
		{"mixed-unicode-odd-79", 79, 12, 200, 600_000, 0},
		{"mixed-unicode-even-80", 80, 12, 200, 600_000, 0},
		{"stream-hello-bare-lf", 80, 10, 300, 400_000, 1},
		{"stream-unicode-emoji-wrap", 79, 10, 300, 400_000, 2},
		{"narrow-wide-edge-5", 5, 6, 150, 200_000, 0},
		{"combining-and-broken-utf8", 17, 8, 150, 300_000, 3},
	}

	for ci, cfg := range configs {
		t.Run(cfg.name, func(t *testing.T) {
			rng := rand.New(rand.NewSource(int64(20270102 + ci*97)))
			var buf []byte
			switch cfg.mode {
			case 0:
				for len(buf) < cfg.targetLen {
					buf = append(buf, tokens[rng.Intn(len(tokens))]...)
				}
			case 1:
				sgrs := []string{"\x1b[1;32m", "\x1b[31m", "\x1b[1;38;5;208m", "\x1b[38;2;40;180;50m", "\x1b[0m", "\x1b[m"}
				words := []string{"hello ", "world", "foo ", "   ", "\t", "bar", "日本語", "✓ ", "🚀"}
				for len(buf) < cfg.targetLen {
					buf = append(buf, words[rng.Intn(len(words))]...)
					if rng.Intn(2) == 0 {
						buf = append(buf, sgrs[rng.Intn(len(sgrs))]...)
					}
					if rng.Intn(3) == 0 {
						if rng.Intn(3) == 0 {
							buf = append(buf, "\r\n"...)
						} else {
							buf = append(buf, '\n')
						}
					}
				}
			case 2:
				uni := []string{"héllo ", "wörld ", "日本語 ", "✓ ", "🚀 ", "😀", "abcdefgh ", "\n", "\r\n", "e\u0301", "👨‍👩‍👧‍👦"}
				for len(buf) < cfg.targetLen {
					buf = append(buf, uni[rng.Intn(len(uni))]...)
				}
			case 3:
				comb := []string{
					"e", "a", "日", "✓", "😀", "👩", "\u0301", "\u0302", "\u0308", "\u200d", "\ufe0f", "\ufe0e",
					"\U0001f3fd", "\x80", "\xc0\xaf", "\xe2\x9c", "\xf0\x9f\x9a", "\xed\xa0\x80", "\xff", " ", "\n",
				}
				for len(buf) < cfg.targetLen {
					buf = append(buf, comb[rng.Intn(len(comb))]...)
				}
			}

			got := NewEmulator(cfg.cols, cfg.rows)
			got.SetScrollbackMaxLines(cfg.maxSB)
			defer func() { _ = got.Close() }()
			want := NewEmulator(cfg.cols, cfg.rows)
			want.SetScrollbackMaxLines(cfg.maxSB)
			defer func() { _ = want.Close() }()
			want.refMode = true

			for off := 0; off < len(buf); {
				step := 1 + rng.Intn(4096)
				if rng.Intn(5) == 0 {
					step = 1 + rng.Intn(7)
				}
				end := min(off+step, len(buf))
				chunk := buf[off:end]
				if _, err := got.Write(chunk); err != nil {
					t.Fatalf("got.Write: %v", err)
				}
				if _, err := want.Write(chunk); err != nil {
					t.Fatalf("want.Write: %v", err)
				}
				off = end
			}
			assertEmulatorsIdentical(t, fmt.Sprintf("%s (%d bytes)", cfg.name, len(buf)), got, want)
		})
	}
}

func TestWriteBenchStreamsMatchRefMode(t *testing.T) {
	repeat := func(s string, n int) []byte { return []byte(strings.Repeat(s, n/len(s))) }
	cases := []struct {
		name string
		data []byte
	}{
		{"plain", repeat(strings.Repeat("abcdefgh ", 8)+"\r\n", 128<<10)},
		{"longline", repeat("abcdefgh ", 128<<10)},
		{"unicode", repeat("héllo wörld 日本語 ✓ ", 128<<10)},
		{"hello", repeat("hello \x1b[1;32mworld\x1b[0m\n", 128<<10)},
		{"emoji", repeat("deploy 🚀 status 😀 ok 🔥 ", 128<<10)},
		{"combining", repeat("cafe\u0301 re\u0301sume\u0301 nai\u0308ve ", 128<<10)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NewEmulator(80, 24)
			got.SetScrollbackMaxLines(1000)
			defer func() { _ = got.Close() }()
			want := NewEmulator(80, 24)
			want.SetScrollbackMaxLines(1000)
			defer func() { _ = want.Close() }()
			want.refMode = true

			const chunk = 32 << 10
			for off := 0; off < len(tc.data); off += chunk {
				seg := tc.data[off:min(off+chunk, len(tc.data))]
				_, _ = got.Write(seg)
				_, _ = want.Write(seg)
			}
			assertEmulatorsIdentical(t, tc.name, got, want)
		})
	}
}

// TestWideCharacterAtTheEdgeWithoutAutowrap writes the same text in one call
// and one character per call. A wide character whose right half is overwritten
// must lose its lead cell in both.
func TestWideCharacterAtTheEdgeWithoutAutowrap(t *testing.T) {
	compare := func(t *testing.T, cols int, parts []string) {
		t.Helper()
		got, want := NewEmulator(cols, 3), NewEmulator(cols, 3)
		defer func() { _, _ = got.Close(), want.Close() }()
		_, _ = got.Write([]byte(strings.Join(parts, "")))
		for _, p := range parts {
			_, _ = want.Write([]byte(p))
		}
		assertEmulatorsIdentical(t, fmt.Sprintf("%q", parts), got, want)
	}
	for _, parts := range [][]string{
		{"\x1b[?7l", "a", "b", "日", "é"},
		{"\x1b[?7l", "a", "b", "日", "c"},
		{"\x1b[?7l", "日", "🔥", "é"},
		{"\x1b[?69h", "\x1b[1;3s", "\x1b[?7l", "a", "日", "é"},
	} {
		compare(t, 4, parts)
	}
	rng := rand.New(rand.NewSource(7))
	tokens := []string{"a", "é", "日", "한", "🔥", "✓", "b", "\r", "\x1b[?7h", "\x1b[?7l", "\x1b[2G", "\r\n"}
	for range 20000 {
		parts := []string{"\x1b[?7l"}
		for range 4 + rng.Intn(14) {
			parts = append(parts, tokens[rng.Intn(len(tokens))])
		}
		compare(t, 4+rng.Intn(5), parts)
	}
}

// TestTextWithoutSpacesAfterASplitCharacter compares text that arrives in
// pieces, cut inside characters, with the same text read rune by rune.
func TestTextWithoutSpacesAfterASplitCharacter(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	tokens := []string{
		"─", "│", "┌", "═", "日", "本", "語", "한", "é", "ж", "✓", "🔥", "👩", "💻", "🏽", "\u200d", "\ufe0f", "\u0301",
		"🇯", "🇵", "क", "\u094d", "ष", "\u0600", "ก", "\u0e33", "ᄀ", "ᅡ", "☀", "a", "\x1b[1m", "\r\n", "\x1b[?7l", "\x1b[?7h", "\x1b(0q\x1b(B",
	}
	for range 30000 {
		var b strings.Builder
		for range 3 + rng.Intn(14) {
			b.WriteString(tokens[rng.Intn(len(tokens))])
		}
		text, cols := b.String(), 4+rng.Intn(6)
		got, want := NewEmulator(cols, 3), NewEmulator(cols, 3)
		want.refMode = true
		var cuts []int
		for rest := []byte(text); len(rest) > 0; {
			n := 1 + rng.Intn(len(rest))
			_, _ = got.Write(rest[:n])
			_, _ = want.Write(rest[:n])
			cuts, rest = append(cuts, n), rest[n:]
		}
		assertEmulatorsIdentical(t, fmt.Sprintf("%q in pieces of %v", text, cuts), got, want)
		_, _ = got.Close(), want.Close()
		if t.Failed() {
			return
		}
	}
}

func TestASCIIRunLenMatchesByteScan(t *testing.T) {
	var buf [96]byte
	for i := range buf {
		buf[i] = 'a' + byte(i%26)
	}
	for pos := range 65 {
		for b := range 256 {
			orig := buf[pos]
			buf[pos] = byte(b)
			want := 0
			for want < len(buf) && buf[want] >= 0x20 && buf[want] < 0x7f {
				want++
			}
			got := asciiRunLen(buf[:])
			gotLong := asciiRunLenLong(buf[:])
			buf[pos] = orig
			if got != want || gotLong != want {
				t.Fatalf("pos=%d byte=0x%02x: got (%d, %d) want %d", pos, b, got, gotLong, want)
			}
		}
	}
}

func TestStreamLongASCIIAndLogsEdgeParity(t *testing.T) {
	var logsBuf strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&logsBuf, "%09d INFO request handled path=/api/v1/items/%d status=200 dur=%dms bytes=%d\r\n", i, i, i%90, 1000+i%9000)
	}
	longWithSpaces := []byte(strings.Repeat("abc   def   ", 4000))
	cases := []struct {
		name  string
		cols  int
		rows  int
		maxSB int
		chunk int
		data  []byte
	}{
		{"logs-32k", 80, 24, 1000, 32 << 10, []byte(logsBuf.String())},
		{"logs-4k", 80, 24, 500, 4096, []byte(logsBuf.String())},
		{"long-exact-mult", 80, 24, 600, 24 * 80, []byte(strings.Repeat("abcdefghij", 2000))},
		{"long-exact-plus1", 80, 24, 600, 25*80 + 1, []byte(strings.Repeat("abcdefghij", 2000))},
		{"long-exact-minus1", 80, 24, 600, 25*80 - 1, []byte(strings.Repeat("abcdefghij", 2000))},
		{"long-trailing-spaces", 80, 24, 600, 16 << 10, longWithSpaces},
		{"long-wide-140", 140, 24, 600, 32 << 10, []byte(strings.Repeat("0123456789", 8000))},
		{"long-colored", 80, 24, 600, 16 << 10, append([]byte("\x1b[32m"), bytes.Repeat([]byte("abcdefgh "), 4000)...)},
		{"logs-then-esc", 80, 24, 600, 32 << 10, append([]byte(logsBuf.String()[:60000]), []byte("\x1b[2;3H\x1b[31mhi\x1b[0m")...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NewEmulator(tc.cols, tc.rows)
			got.SetScrollbackMaxLines(tc.maxSB)
			defer func() { _ = got.Close() }()
			want := NewEmulator(tc.cols, tc.rows)
			want.SetScrollbackMaxLines(tc.maxSB)
			defer func() { _ = want.Close() }()
			want.refMode = true

			var gotTrim, wantTrim int
			got.scrs[0].scrollback.SetOnTrim(func(n int) { gotTrim += n })
			want.scrs[0].scrollback.SetOnTrim(func(n int) { wantTrim += n })

			for off := 0; off < len(tc.data); off += tc.chunk {
				seg := tc.data[off:min(off+tc.chunk, len(tc.data))]
				_, _ = got.Write(seg)
				_, _ = want.Write(seg)
			}
			assertEmulatorsIdentical(t, tc.name, got, want)
			if gotTrim != wantTrim {
				t.Fatalf("%s: trim count got %d want %d", tc.name, gotTrim, wantTrim)
			}
		})
	}
}

func TestCustomOnTrimCallbackStepsPreserveBatching(t *testing.T) {
	record := func(cols, rows, maxSB int, ref bool, writes ...[]byte) ([]string, []int) {
		em := NewEmulator(cols, rows)
		em.SetScrollbackMaxLines(maxSB)
		defer func() { _ = em.Close() }()
		em.refMode = ref
		var events []string
		var counts []int
		sb := em.scrs[0].scrollback
		sb.SetOnTrim(func(n int) {
			var b strings.Builder
			if sb.Len() > 0 {
				for _, c := range sb.Line(0) {
					if c.Content != "" {
						b.WriteString(c.Content)
					}
				}
			}
			events = append(events, fmt.Sprintf("%d:%s", n, strings.TrimSpace(b.String())))
			counts = append(counts, n)
		})
		for _, w := range writes {
			_, _ = em.Write(w)
		}
		return events, counts
	}

	gotSU, _ := record(6, 4, 2, false, []byte("a\r\nb\r\nc\r\nd\r\ne\r\nf\r\n"), []byte("\x1b[3S"))
	wantSU, _ := record(6, 4, 2, true, []byte("a\r\nb\r\nc\r\nd\r\ne\r\nf\r\n"), []byte("\x1b[3S"))
	if strings.Join(gotSU, ",") != strings.Join(wantSU, ",") {
		t.Fatalf("CSI 3 S trim steps: got %v, want %v", gotSU, wantSU)
	}

	var longLines strings.Builder
	for i := range 320 {
		fmt.Fprintf(&longLines, "line-%04d %s\r\n", i, strings.Repeat("x", 50))
	}
	_, gotLong := record(80, 24, 50, false, []byte(longLines.String()))
	wantLong := []int{77, 104, 25, 40, 1}
	if fmt.Sprint(gotLong) != fmt.Sprint(wantLong) {
		t.Fatalf("long lines trim counts: got %v, want %v", gotLong, wantLong)
	}

	longASCII := []byte(strings.Repeat("abcdefgh ", 4000))
	_, gotWrap := record(80, 24, 50, false, longASCII)
	for i, c := range gotWrap {
		if c > 104 {
			t.Fatalf("long wrapped ASCII trim[%d] = %d exceeds 128-row ring batch (got %v)", i, c, gotWrap)
		}
	}
	if len(gotWrap) < 4 {
		t.Fatalf("long wrapped ASCII trim events = %v, expected 128-row ring batches", gotWrap)
	}
}
