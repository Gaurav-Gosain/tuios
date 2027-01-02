package cellstr

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

func segmented(s string) (int, int) {
	g := graphemes.FromString(s).First()
	return len(g), ClusterWidth(g)
}

// TestClusterMatchesTheSegmenter holds the short way of cluster to the
// segmenter, for every character beside one of each kind that can join it.
func TestClusterMatchesTheSegmenter(t *testing.T) {
	var near []string
	for _, r := range []rune{
		'a', ' ', 0x301, 0x200d, 0xfe0f, 0x20e3, 0xe9, 0x44f, 0x634, 0x64e, 0x600, 0x915, 0x94d, 0xe33, 0xe01,
		0x1100, 0x1161, 0x11a8, 0xac00, 0xac01, 0x4e16, 0x3001, 0x3099, 0xff9e, 0x2500, 0x2764, 0x25b6,
		0x1f468, 0x1f3fb, 0x1f1e6, 0xe0b0, 0x2014, 0xe0020,
	} {
		near = append(near, string(r))
	}
	near = append(near, "\xff", "\xc3", "\xe2\x80")
	check := func(s string) {
		if c := s[0]; c < 0x20 || c == 0x7f || c >= 0x80 && (c < 0xc2 || c > 0xf4) {
			return
		}
		n, w := cluster(s)
		if wn, ww := segmented(s); n != wn || w != ww {
			t.Errorf("cluster(%q) = %d, %d, the segmenter says %d, %d", s, n, w, wn, ww)
		}
	}
	for r := rune(0x20); r < 0x20000; r++ {
		if r >= 0xd800 && r < 0xe000 {
			continue
		}
		s := string(r)
		check(s)
		for _, o := range near {
			check(s + o)
			check(o + s)
		}
		if t.Failed() {
			return
		}
	}
	for seed := range uint64(20000) {
		rng := rand.New(rand.NewPCG(seed, 71))
		var b strings.Builder
		for range 1 + rng.IntN(12) {
			b.WriteString(near[rng.IntN(len(near))])
		}
		want := 0
		for s := b.String(); s != ""; {
			n, w, _ := Next(s)
			want += w
			s = s[n:]
		}
		if got := Width(b.String()); got != want {
			t.Fatalf("Width(%q) = %d, its clusters are %d wide", b.String(), got, want)
		}
		for s := b.String(); s != ""; {
			check(s)
			n, _, _ := Next(s)
			s = s[n:]
		}
	}
}

func BenchmarkScripts(b *testing.B) {
	for _, c := range [][2]string{
		{"latin", "the quick brown fox jumps over the lazy dog and runs away "},
		{"cyrillic", "Съешь ещё этих мягких французских булок, да выпей же чаю "},
		{"japanese", "日本語の文章を、端末に表示する「テスト」です。漢字とかな "},
		{"quotes", "“the quick” brown — fox’s jump… over the • lazy dog → runs "},
		{"hindi", "नमस्ते दुनिया यह एक लंबा वाक्य है जो टर्मिनल की गति "},
	} {
		s := strings.Repeat(c[1], 20)
		b.Run("width/"+c[0], func(b *testing.B) {
			for b.Loop() {
				Width(s)
			}
		})
		b.Run("cut/"+c[0], func(b *testing.B) {
			for b.Loop() {
				Cut(s, 500, "…")
			}
		})
		b.Run("wrap/"+c[0], func(b *testing.B) {
			for b.Loop() {
				Wrap(s, 80, WrapOptions{})
			}
		})
	}
}
