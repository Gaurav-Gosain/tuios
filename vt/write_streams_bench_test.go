package vt_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"tuios.dev/vt"
)

type writeBenchStream struct {
	name string
	data []byte
}

func writeBenchStreams() []writeBenchStream {
	const cols, rows = 80, 24
	repeat := func(s string) []byte { return []byte(strings.Repeat(s, (1<<20)/len(s))) }
	logs := func(lines int) []byte {
		var b strings.Builder
		for i := range lines {
			fmt.Fprintf(&b, "%09d INFO request handled path=/api/v1/items/%d status=200 dur=%dms bytes=%d\r\n", i, i, i%90, 1000+i%9000)
		}
		return []byte(b.String())
	}
	fullscreen := func(frames int) []byte {
		var b strings.Builder
		rng := rand.New(rand.NewSource(7))
		b.WriteString("\x1b[2J\x1b[H")
		for y := 1; y <= rows; y++ {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[38;5;250mline %3d  %s", y, y, strings.Repeat("lorem ipsum dolor ", 4))
		}
		for f := range frames {
			for range 6 {
				fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[1;38;5;%dmupdated %d\x1b[0m", 1+rng.Intn(rows), 1+rng.Intn(cols/2), 30+rng.Intn(200), f)
			}
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[7m frame %5d \x1b[0m", rows, f)
		}
		return []byte(b.String())
	}
	fire := func(frames int) []byte {
		var b strings.Builder
		rng := rand.New(rand.NewSource(42))
		pal := [][3]int{{7, 7, 7}, {31, 7, 7}, {103, 31, 7}, {175, 63, 7}, {223, 95, 7}, {255, 143, 7}, {255, 191, 7}, {255, 255, 255}}
		for range frames {
			b.WriteString("\x1b[H")
			for y := range rows {
				for range cols {
					f, g := pal[rng.Intn(len(pal))], pal[rng.Intn(len(pal))]
					fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", f[0], f[1], f[2], g[0], g[1], g[2])
				}
				if y < rows-1 {
					b.WriteString("\r\n")
				}
			}
		}
		return []byte(b.String())
	}
	return []writeBenchStream{
		{"plain", repeat(strings.Repeat("abcdefgh ", 8) + "\r\n")},
		{"longline", repeat("abcdefgh ")},
		{"unicode", repeat("héllo wörld 日本語 ✓ ")},
		{"hello", repeat("hello \x1b[1;32mworld\x1b[0m\n")},
		{"logs", logs(10000)},
		{"fullscreen", fullscreen(3000)},
		{"fire", fire(30)},
		{"emoji", repeat("deploy 🚀 status 😀 ok 🔥 ")},
		{"combining", repeat("cafe\u0301 re\u0301sume\u0301 nai\u0308ve ")},
	}
}

func BenchmarkWriteStreams(b *testing.B) {
	const (
		cols    = 80
		rows    = 24
		history = 10000
		chunk   = 32 << 10
	)
	for _, s := range writeBenchStreams() {
		b.Run(s.name, func(b *testing.B) {
			t := vt.NewWithScrollback(cols, rows, history)
			defer func() { _ = t.Close() }()
			b.SetBytes(int64(len(s.data)))
			b.ReportAllocs()
			for b.Loop() {
				for off := 0; off < len(s.data); off += chunk {
					if _, err := t.Write(s.data[off:min(off+chunk, len(s.data))]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
	b.Run("unicode-short", func(b *testing.B) {
		data := []byte(strings.Repeat("héllo wörld 日本語 ✓ ", (256<<10)/len("héllo wörld 日本語 ✓ ")))
		t := vt.NewWithScrollback(cols, rows, history)
		defer func() { _ = t.Close() }()
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		for b.Loop() {
			for off := 0; off < len(data); off += 64 {
				if _, err := t.Write(data[off:min(off+64, len(data))]); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("hello-short", func(b *testing.B) {
		data := []byte(strings.Repeat("hello \x1b[1;32mworld\x1b[0m\n", (256<<10)/len("hello \x1b[1;32mworld\x1b[0m\n")))
		t := vt.NewWithScrollback(cols, rows, history)
		defer func() { _ = t.Close() }()
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		for b.Loop() {
			for off := 0; off < len(data); off += 64 {
				if _, err := t.Write(data[off:min(off+64, len(data))]); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
