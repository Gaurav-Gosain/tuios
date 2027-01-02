package vt_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"tuios.dev/vt"
)

var (
	zwj    = string(rune(0x200d))
	vs16   = string(rune(0xfe0f))
	accent = string(rune(0x301))
)

var scriptPieces = []string{
	"Съешь ещё", "ΑΒΓ αβγ", "שלום", "مرحبا", "مَرْحَبًا", "tiếng Việt", "ภาษาไทย", "กำ", "ไทย",
	"“quote” — … •", "日本語、。「」", "ＦＵＬＬ", "ｶﾀｶﾅ", "ﾊﾞ", string([]rune{0xe0b0, 0xf015}), "❯ ➜ ✗", "→←↔", "▶" + vs16, "€",
	"я" + accent, "—" + accent, "가" + string(rune(0x11a8)), "क्षत्रिय", "👨" + zwj + "👩", "я" + zwj, "€" + vs16,
	string([]rune{0x600, 0x661}), "a", " ", "xyz",
	"\x1b[b", "\x1b[3b", "\x1b[17b", "\x1b[200b", "─\x1b[9b", "я\x1b[40b", "世\x1b[7b", "-\x1b[150b", "👍\x1b[3b", "e" + accent + "\x1b[5b",
	"\x1b(0q\x1b[12b\x1b(B", "\x1b[4h", "\x1b[4l", "\x1b[?7l", "\x1b[?7h", "\x1b[31m", "\x1b[1;44m", "\x1b[m",
	"\x1b[?69h\x1b[3;9s", "\x1b[?69l", "\x1b[2;4r", "\x1b[r", "\x1b[2;2H", "\x1b[3G", "\r", "\r\n", "\n", "\b", "\t",
	"\x1b[1\"q", "\x1b[0\"q", "\x1b[?J", "\x1bN", "\x1b[?1049h", "\x1b[?1049l", "\x1b[K",
}

// TestScriptRunsMatchTheSlowPath writes random text in many scripts, with
// repeats, margins and edits, and holds the fast path to the slow one.
func TestScriptRunsMatchTheSlowPath(t *testing.T) {
	for seed := range uint64(1000) {
		rng := rand.New(rand.NewPCG(seed, 70))
		var b strings.Builder
		for range 10 + rng.IntN(50) {
			b.WriteString(scriptPieces[rng.IntN(len(scriptPieces))])
		}
		plan := make([]byte, 24)
		for i := range plan {
			plan[i] = byte(rng.IntN(256))
		}
		plan[0], plan[1] = byte(rng.IntN(24)), byte(rng.IntN(7))
		if !t.Run(fmt.Sprint(seed), func(t *testing.T) { runDifferentialStream(t, []byte(b.String()), plan) }) {
			t.Fatalf("the stream was %q", b.String())
		}
	}
}

func BenchmarkScriptText(b *testing.B) {
	for _, c := range [][2]string{
		{"latin", "the quick brown fox jumps over the lazy dog and runs away\r\n"},
		{"cyrillic", "Съешь ещё этих мягких французских булок, да выпей же чаю\r\n"},
		{"arabic", "مرحبا بالعالم هذا نص عربي طويل لاختبار سرعة الطرفية\r\n"},
		{"vietnamese", "Tiếng Việt có nhiều dấu, nên mỗi chữ đều khác với chữ Latinh\r\n"},
		{"japanese", "日本語の文章を、端末に表示する「テスト」です。漢字とかな\r\n"},
		{"repeat", "\r-\x1b[150b"},
	} {
		data := []byte(strings.Repeat(c[1], 1<<20/len(c[1])))
		b.Run("print/"+c[0], func(b *testing.B) {
			e := vt.NewEmulator(160, 50)
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				_, _ = e.Write(data)
			}
		})
		b.Run("render/"+c[0], func(b *testing.B) {
			e := vt.NewEmulator(160, 50)
			_, _ = e.Write(data)
			for b.Loop() {
				_ = e.Render()
			}
		})
	}
}
