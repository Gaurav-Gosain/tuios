package bench

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cellstr"
)

// corpus returns named groups of strings for the width parity test.
func corpus(t testing.TB) map[string][]string {
	c := map[string][]string{}
	var single, vs16, comb, zwj []string
	for r := rune(0); r <= 0x10ffff; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		s := string(r)
		single = append(single, s)
		if r%7 == 0 || (r >= 0x1f000 && r < 0x1fb00) || (r >= 0x2000 && r < 0x3000) {
			vs16 = append(vs16, s+"\uFE0F", s+"\uFE0E")
			comb = append(comb, s+"\u0301", "a"+s, s+"a")
			zwj = append(zwj, s+"\u200D\U0001F600", "\U0001F468\u200D"+s)
		}
	}
	c["code points"] = single
	c["with VS15 and VS16"] = vs16
	c["with combining marks"] = comb
	c["ZWJ joins"] = zwj
	var emoji []string
	for a := rune(0x1f1e6); a <= 0x1f1ff; a++ {
		for b := rune(0x1f1e6); b <= 0x1f1ff; b++ {
			emoji = append(emoji, string(a)+string(b))
		}
	}
	for r := rune(0x1f300); r < 0x1fb00; r++ {
		for tone := rune(0x1f3fb); tone <= 0x1f3ff; tone++ {
			emoji = append(emoji, string(r)+string(tone))
		}
	}
	for _, k := range "#*0123456789" {
		emoji = append(emoji, string(k)+"\uFE0F\u20E3", string(k)+"\u20E3")
	}
	emoji = append(emoji,
		"\U0001F468\u200D\U0001F469\u200D\U0001F467\u200D\U0001F466",
		"\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F",
		"\U0001F3F3\uFE0F\u200D\U0001F308", "\U0001F9D1\U0001F3FD\u200D\U0001F4BB",
		"\u2764\uFE0F\u200D\U0001F525")
	c["emoji sequences"] = emoji
	c["grapheme break test"] = graphemeBreakTest(t)
	for _, f := range []string{"sample.txt", "UTF-8-test.txt", "test_cases.txt"} {
		c["displaywidth "+f] = lines(t, dwTestdata+f)
	}
	c["random mixed with escapes"] = randomMixed(200000)
	c["random with 8-bit controls"] = random8bit(200000)
	return c
}

var dwTestdata = os.Getenv("HOME") + "/go/pkg/mod/github.com/clipperhouse/displaywidth@v0.11.0/testdata/"

func lines(t testing.TB, path string) []string {
	f, err := os.Open(path)
	if err != nil {
		t.Logf("skip %s: %v", path, err)
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

// graphemeBreakTest reads the Unicode test file in vt/testdata and returns
// every test string, joined.
func graphemeBreakTest(t testing.TB) []string {
	var out []string
	for _, l := range lines(t, "../../vt/testdata/unicode/GraphemeBreakTest.txt") {
		if i := strings.IndexByte(l, '#'); i >= 0 {
			l = l[:i]
		}
		var b strings.Builder
		for _, f := range strings.Fields(l) {
			if f == "÷" || f == "×" {
				continue
			}
			var r rune
			fmt.Sscanf(f, "%X", &r)
			b.WriteRune(r)
		}
		if b.Len() > 0 {
			out = append(out, b.String())
		}
	}
	return out
}

var pieces = []string{
	"a", "hello ", "x", " ", "日本", "語", "テキスト", "e\u0301", "e\u0301", "\u0301", "\u200D", "\uFE0F",
	"👍", "🏽", "👨‍👩‍👧", "🇯", "🇵", "❤", "\t", "\n", "\r", "\x7f", "\x00",
	"\x1b[31m", "\x1b[m", "\x1b[1;38;2;10;20;30m", "\x1b[38:5:200m", "\x1b]8;;https://e.x\x1b\\", "\x1b]8;;\x07",
	"\x1b]0;title\x07", "\x1bP1$r\x1b\\", "\x1b_Ga=T\x1b\\", "\x1b(B", "\x1b7", "\x1b",
	"\xc2\x9b", "\u00a0", "\u00ad", "\u3000", "\uff21", "\u0e01\u0e33", "\u1100\u1161\u11a8",
}

// randomMixed returns n strings of valid UTF-8 built from pieces.
func randomMixed(n int) []string {
	rng := rand.New(rand.NewPCG(1, 2))
	out := make([]string, n)
	for i := range out {
		var b strings.Builder
		for k := rng.IntN(12) + 1; k > 0; k-- {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		out[i] = b.String()
	}
	return out
}

// TestWidthParity checks that cellstr.Width agrees with ansi.StringWidth, the
// width every Charm library and tuios uses today, on the whole corpus.
func TestWidthParity(t *testing.T) {
	total, bad := 0, 0
	for name, group := range corpus(t) {
		miss := 0
		for _, s := range group {
			total++
			if !utf8.ValidString(s) {
				continue
			}
			if a, b := ansi.StringWidth(s), cellstr.Width(s); a != b {
				if miss < 5 {
					t.Errorf("%s: Width(%q) = %d, ansi.StringWidth = %d", name, s, b, a)
				}
				miss++
			}
		}
		t.Logf("%-28s %8d strings, %d differ", name, len(group), miss)
		bad += miss
	}
	t.Logf("total %d strings, %d differ", total, bad)
}

// FuzzWidthParity checks cellstr.Width against ansi.StringWidth on valid
// UTF-8 the fuzzer makes up.
func FuzzWidthParity(f *testing.F) {
	for _, s := range randomMixed(64) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		if a, b := ansi.StringWidth(s), cellstr.Width(s); a != b {
			t.Fatalf("Width(%q) = %d, ansi.StringWidth = %d", s, b, a)
		}
	})
}

// random8bit joins pieces that hold C1 controls, stray bytes of 0x80 and
// more, and UTF-8 text inside strings, so 8-bit sequences and their ends are
// measured the same way as x/ansi measures them.
func random8bit(n int) []string {
	pieces := []string{"a", " ", "本", "é", "😀", "\x9b31m", "\x9b3", "\x9d0;t\x07",
		"\x9d8;;u\x9c", "\x90q\x9c", "\x98x\x9c", "\x1b]本\x07", "\x1bP0p本\x1b\\", "\x1bX本", "\x1b[", "\x1bP",
		"\x1b", "\x9c", "\x18", "\x07"}
	for b := 0x80; b <= 0xff; b++ {
		pieces = append(pieces, string([]byte{byte(b)}))
	}
	r := rand.New(rand.NewPCG(8, 8))
	out := make([]string, n)
	var b strings.Builder
	for i := range out {
		b.Reset()
		for k := r.IntN(8) + 1; k > 0; k-- {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		out[i] = b.String()
	}
	return out
}
