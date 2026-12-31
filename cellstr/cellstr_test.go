package cellstr

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWidth(t *testing.T) {
	for _, c := range []struct {
		s string
		w int
	}{
		{"", 0},
		{"hello", 5},
		{"the quick brown fox jumps", 25},
		{"\x1b[31mred\x1b[m", 3},
		{"\x1b]8;;https://x.y\x1b\\link\x1b]8;;\x1b\\", 4},
		{"\x1b]8;;https://x.y\alink\x1b]8;;\a", 4},
		{"日本語", 6},
		{"e\u0301", 1},
		{"abcdefge\u0301", 8},
		{"👍🏽", 2},
		{"👨‍👩‍👧‍👦", 2},
		{"❤️", 2},
		{"❤", 1},
		{"🇯🇵", 2},
		{"a\tb\nc", 3},
		{"\x7f", 0},
		{"\x1b", 0},
		{"\x1b[", 0},
		{"\x1bPq#0;2;0;0;0\x1b\\x", 1},
		{"\x1b_Gf=100;AAAA\x1b\\", 0},
		{"\x1b(Bx", 1},
		{"\xff", 0},
		{"a\x9b31mb", 2},
		{"\x1b]本x", 1},
		{"\x9d朝0", 0},
		{"\x1bPq朝朝0\aX", 1},
		{"\x1b]\xf0\x9c\x9b\x9d0\aX", 1},
	} {
		if got := Width(c.s); got != c.w {
			t.Errorf("Width(%q) = %d, want %d", c.s, got, c.w)
		}
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		tail string
		want string
	}{
		{"hello", 10, "…", "hello"},
		{"hello", 5, "…", "hello"},
		{"hello world", 5, "…", "hell…"},
		{"hello world", 5, "", "hello"},
		{"hello", 0, "…", ""},
		{"hello", 1, "...", "h"},
		{"\x1b[31mhello world\x1b[m", 6, "…", "\x1b[31mhello…\x1b[m"},
		{"日本語テキスト", 5, "…", "日本…"},
		{"日本語テキスト", 4, "", "日本"},
		{"日本語テキスト", 5, "", "日本"},
		{"ab👍🏽cd", 3, "", "ab"},
		{"\x1b]8;;u\x1b\\link text\x1b]8;;\x1b\\", 4, "", "\x1b]8;;u\x1b\\link\x1b]8;;\x1b\\"},
		{"abc\x1b[1mdef\x1b[22mghi", 4, "", "abc\x1b[1md\x1b[22m"},
		{"a\tbcdef", 3, "", "a\tbc"},
		{"abcdefge\u0301", 8, "", "abcdefge\u0301"},
		{"abcdefge\u0301x", 8, "", "abcdefge\u0301"},
		{"ab\x1b\xd1\xa70d", 2, "", "ab"},
		{"ab\x1b[3\xd1\xa71mdef", 2, "", "ab"},
		{"0\x9b3\xd1\xa71mxy", 1, "", "0"},
		{"ab\x1b\xd1\xa70d", 3, "…", "ab…"},
		{"a\x1b\xd1\xa7b", 2, "", "a\x1b\xd1\xa7"},
		{"ab\x1b\x1bécd", 3, "…", "ab…"},
		{"ab\x1b\x1bécd", 3, ".", "ab."},
		{"ab\x9b\x1bécd", 3, ".", "ab."},
		{"ab\x1b]本xy", 1, "", "a\x1b]本"},
		{"ab\x1bPq本xy", 1, "", "a\x1bPq本"},
		{"ab\x1b]朝0\axy", 1, "", "a\x1b]朝0\a"},
		{"ab\x1bPq朝朝0\axy", 1, "", "a\x1bPq朝朝0\a"},
		{"ab\x1bP\x1b✜xyz\x1b[m", 1, "", "a\x1bP\x1b✜\x1b[m"},
	} {
		got := Cut(c.s, c.n, c.tail)
		if got != c.want {
			t.Errorf("Cut(%q, %d, %q) = %q, want %q", c.s, c.n, c.tail, got, c.want)
		}
		if w := Width(got); w > max(c.n, 0) {
			t.Errorf("Cut(%q, %d) width %d", c.s, c.n, w)
		}
	}
}

func TestCutReturnsInput(t *testing.T) {
	s := strings.Repeat("abc ", 10)
	if a := testing.AllocsPerRun(100, func() { _ = Cut(s, 40, "…") }); a != 0 {
		t.Errorf("Cut of a fitting string allocates %v times", a)
	}
}

func TestCutLeft(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		head string
		want string
	}{
		{"/home/user/dev/project", 10, "…", "…v/project"},
		{"/home", 10, "…", "/home"},
		{"\x1b[2m/a/b/c/\x1b[22mfile", 6, "…", "\x1b[2m…/\x1b[22mfile"},
		{"日本語テキスト", 5, "", "スト"},
		{"日本語テキスト", 4, "", "スト"},
	} {
		if got := CutLeft(c.s, c.n, c.head); got != c.want {
			t.Errorf("CutLeft(%q, %d, %q) = %q, want %q", c.s, c.n, c.head, got, c.want)
		}
	}
}

func TestCutMiddle(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		mid  string
		want string
	}{
		{"abcdefghij", 5, "…", "ab…ij"},
		{"abcdefghij", 6, "…", "abc…ij"},
		{"abcdefghij", 10, "…", "abcdefghij"},
		{"\x1b[1mabcdefghij\x1b[m", 5, "…", "\x1b[1mab…ij\x1b[m"},
	} {
		if got := CutMiddle(c.s, c.n, c.mid); got != c.want {
			t.Errorf("CutMiddle(%q, %d, %q) = %q, want %q", c.s, c.n, c.mid, got, c.want)
		}
	}
}

func TestWrap(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		hard bool
		want []string
	}{
		{"the quick brown fox", 10, false, []string{"the quick", "brown fox"}},
		{"the quick brown fox", 9, false, []string{"the quick", "brown fox"}},
		{"abcdefghijkl", 5, false, []string{"abcde", "fghij", "kl"}},
		{"ab cdefghijkl", 5, false, []string{"ab", "cdefg", "hijkl"}},
		{"a\nb c", 10, false, []string{"a", "b c"}},
		{"abcdef", 4, true, []string{"abcd", "ef"}},
		{"ab cd ef", 4, true, []string{"ab c", "d ef"}},
		{"日本語テキスト", 5, true, []string{"日本", "語テ", "キス", "ト"}},
		{"\x1b[31mred text here\x1b[m", 8, false, []string{"\x1b[31mred text\x1b[m", "\x1b[31mhere\x1b[m"}},
		{"\x1b]8;;u\x1b\\one two\x1b]8;;\x1b\\", 4, false, []string{"\x1b]8;;u\x1b\\one\x1b]8;;\x1b\\", "\x1b]8;;u\x1b\\two\x1b]8;;\x1b\\"}},
		{"word      ", 5, false, []string{"word"}},
		{"", 5, false, []string{""}},
	} {
		got := Wrap(c.s, c.n, WrapOptions{Hard: c.hard})
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("Wrap(%q, %d, hard=%v) = %q, want %q", c.s, c.n, c.hard, got, c.want)
		}
	}
}

func TestGraphemes(t *testing.T) {
	var gs []string
	var ws []int
	for g, w := range Graphemes("a\x1b[1mé👍🏽\x1b[m日") {
		gs = append(gs, g)
		ws = append(ws, w)
	}
	if strings.Join(gs, ",") != "a,é,👍🏽,日" || len(ws) != 4 || ws[2] != 2 || ws[3] != 2 {
		t.Errorf("Graphemes = %q %v", gs, ws)
	}
}

func TestRunes(t *testing.T) {
	if got := Runes("héllo", 2); got != "hé" {
		t.Errorf("Runes = %q", got)
	}
}

func FuzzCut(f *testing.F) {
	for _, s := range []string{"hello world", "\x1b[31m日本語\x1b[m text", "👨‍👩‍👧‍👦 a e\u0301", "\x1b]8;;u\x1b\\x\x1b]8;;\x1b\\"} {
		f.Add(s, 5, "…")
	}
	f.Fuzz(func(t *testing.T, s string, n int, tail string) {
		n %= 200
		valid := utf8.ValidString(s) && utf8.ValidString(tail)
		got, gw := CutMeasured(s, n, tail)
		w := Width(got)
		if w != gw {
			t.Fatalf("CutMeasured(%q, %d, %q) = %q, width %d, says %d", s, n, tail, got, w, gw)
		}
		if valid && n > 0 && w > n {
			t.Fatalf("Cut(%q, %d, %q) = %q, width %d", s, n, tail, got, w)
		}
		if n > 0 && Width(s) <= n && got != s {
			t.Fatalf("Cut(%q, %d) changed a fitting string to %q", s, n, got)
		}
		l := CutLeft(s, n, tail)
		if valid && n > 0 && Width(l) > n {
			t.Fatalf("CutLeft(%q, %d, %q) = %q, width %d", s, n, tail, l, Width(l))
		}
		m := CutMiddle(s, n, tail)
		if valid && n > 0 && Width(m) > n {
			t.Fatalf("CutMiddle(%q, %d, %q) = %q, width %d", s, n, tail, m, Width(m))
		}
		if valid && !utf8.ValidString(got) {
			t.Fatalf("Cut(%q, %d, %q) = %q, invalid UTF-8", s, n, tail, got)
		}
	})
}

func FuzzWrap(f *testing.F) {
	for _, s := range []string{"the quick brown fox", "\x1b[31m日本語\x1b[m text here", "a\nb  c   d"} {
		f.Add(s, 5, false)
	}
	f.Fuzz(func(t *testing.T, s string, n int, hard bool) {
		n %= 100
		lines := Wrap(s, n, WrapOptions{Hard: hard})
		if n < 1 || !utf8.ValidString(s) {
			return
		}
		total := 0
		for _, l := range lines {
			w := Width(l)
			total += w
			if w > n {
				if n != 1 || w != 2 {
					t.Fatalf("Wrap(%q, %d, %v) line %q width %d", s, n, hard, l, w)
				}
			}
		}
		if hard && utf8.ValidString(s) && total != Width(s) {
			t.Fatalf("Wrap(%q, %d, hard) lost cells: %d of %d", s, n, total, Width(s))
		}
	})
}
