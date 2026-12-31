package oneline

import (
	"math/rand/v2"
	"strings"
	"testing"
)

var clipParts = []string{
	" ", "  ", "\n", "\t", "\r\n", "\f", "\v", string(rune(0xa0)), string(rune(0x2003)), string(rune(0x85)), "\xff",
	"bearer", "Basic", "abcdefgh", "abcdefgh12345678", "--token", "-auth", "--password=", "--secret ", "=",
	"API_KEY=", "MY_TOKEN=x", "https://", "user:pass@", "host/", "://a:b@c", "日本", "-", "word", "it's",
	"0123456789abcdef0123456789abcdef", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bearer ", "--api-key ",
}

func randomText(r *rand.Rand, size int) string {
	var b strings.Builder
	spaces := r.IntN(4)
	for b.Len() < size {
		b.WriteString(clipParts[r.IntN(len(clipParts))])
		if r.IntN(4) < spaces {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func TestClipOfALongTextReadsLikeAFullRead(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	check := func(s string) {
		t.Helper()
		if got, want := Clip(s), clipLine(redactedLine(s)); got != want {
			t.Fatalf("Clip(%q)\n got %q\nwant %q", s, got, want)
		}
	}
	for range 3000 {
		s := randomText(r, clipRead-60+r.IntN(400))
		check(s)
		check(strings.Repeat(" ", r.IntN(clipRead+40)) + s)
		check(strings.Repeat("x", clipRead-r.IntN(40)) + s)
		check("API_KEY=" + strings.Repeat("x", clipRead-r.IntN(60)) + s)
		check(strings.Repeat("API_KEY="+strings.Repeat("s", 60)+" ", 10+r.IntN(8)) + s)
	}
}

func TestClipOfALongTextStaysCheap(t *testing.T) {
	short := strings.Repeat("echo one line of a script\n", 100)
	long := strings.Repeat(short, 100)
	cost := func(s string) float64 { return testing.AllocsPerRun(20, func() { Clip(s) }) }
	if a, b := cost(short), cost(long); b > a+5 {
		t.Fatalf("Clip of 100 times the text allocates %.0f times, and %.0f for the short text", b, a)
	}
}
