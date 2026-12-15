package glint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkLine scans one line of Go.
func BenchmarkLine(b *testing.B) {
	src := "func handler(w http.ResponseWriter, r *http.Request) error {"
	toks := make([]Token, 0, 64)
	var st State
	b.ReportAllocs()
	for b.Loop() {
		_, toks = langGo.Line(st, src, toks[:0])
	}
}

type benchFile struct {
	l     Lang
	lines []string
}

// loadBench reads the files GLINT_BENCH names, a glob.
func loadBench(b testing.TB) (fs []benchFile, lines, size int) {
	glob := os.Getenv("GLINT_BENCH")
	if glob == "" {
		b.Skip("set GLINT_BENCH to a glob")
	}
	paths, _ := filepath.Glob(glob)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil || strings.HasSuffix(p, ".ref") {
			continue
		}
		ls := strings.Split(string(data), "\n")
		fs = append(fs, benchFile{Detect(p, ls[0]), ls})
		lines += len(ls)
		size += len(data)
	}
	if len(fs) == 0 {
		b.Skip("no files")
	}
	return fs, lines, size
}

func perLine(b *testing.B, lines int) {
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(lines), "ns/line")
}

// BenchmarkFiles scans the GLINT_BENCH files with their languages.
func BenchmarkFiles(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	b.ReportAllocs()
	toks := make([]Token, 0, 256)
	for b.Loop() {
		for _, x := range fs {
			var st State
			for _, line := range x.lines {
				st, toks = x.l.Line(st, line, toks[:0])
			}
		}
	}
	perLine(b, n)
}

var floorClass = func() (t [256]uint8) {
	for c := 0; c < 256; c++ {
		b := byte(c)
		switch {
		case isSpace(b):
			t[c] = 0
		case isWord(b):
			t[c] = 1
		case isDigit(b):
			t[c] = 2
		default:
			t[c] = 3
		}
	}
	return
}()

var floorSink uint32

// BenchmarkFloorRead reads each byte through a 256-entry class table and
// writes nothing: the least a scanner can do.
func BenchmarkFloorRead(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	var acc uint32
	for b.Loop() {
		for _, x := range fs {
			for _, line := range x.lines {
				for i := 0; i < len(line); i++ {
					acc += uint32(floorClass[line[i]])
				}
			}
		}
	}
	floorSink = acc
	perLine(b, n)
}

// BenchmarkFloorBranchless writes a token at every class change with no
// branch on the data: the token store always happens, and the index moves
// only on a change.
func BenchmarkFloorBranchless(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	toks := make([]Token, 4096)
	var sink int
	for b.Loop() {
		for _, x := range fs {
			for _, line := range x.lines {
				if len(line) == 0 || len(line) >= len(toks) {
					continue
				}
				k := 0
				prev := floorClass[line[0]]
				for i := 1; i < len(line); i++ {
					c := floorClass[line[i]]
					toks[k] = tok(i, Class(prev))
					d := 0
					if c != prev {
						d = 1
					}
					k += d
					prev = c
				}
				toks[k] = tok(len(line), Class(prev))
				sink += k
			}
		}
	}
	floorSink = uint32(sink)
	perLine(b, n)
}

func wideRuns(line string, toks []Token) []Token {
	for i := 0; i < len(line); {
		c := line[i]
		j := i + 1
		if c == ' ' || c == '\t' {
			j = spaceEnd(line, j)
		} else if isWord(c) {
			j = wordEnd(line, j)
		}
		toks = append(toks, tok(j, Class(c&7)))
		i = j
	}
	return toks
}

// bitmapRuns classes eight bytes at a time into word, space and other bytes,
// finds the class changes as a bit mask and writes one token per run into
// out. The tail is one overlapping load shifted down, so no byte loop runs.
func bitmapRuns(line string, out *[256]Token) int {
	n := len(line)
	if n == 0 {
		return 0
	}
	var pw, ps uint64
	t := 0
	i := 0
	for {
		var v uint64
		valid := uint64(hi8)
		rem := n - i
		if rem >= 8 {
			v = load8(line, i)
		} else if n >= 8 {
			v = load8(line, n-8) >> (uint(8-rem) * 8)
			valid = hi8 >> (uint(8-rem) * 8)
		} else {
			for k := 0; k < rem; k++ {
				v |= uint64(line[i+k]) << (8 * k)
			}
			valid = hi8 >> (uint(8-rem) * 8)
		}
		v7 := v & lw8
		f := v7 | lo8*0x20
		w := ((f+lo8*(0x80-'a'))&^(f+lo8*(0x7F-'z')) | (v7+lo8*(0x80-'0'))&^(v7+lo8*(0x7F-'9')) | zeroBytes(v^lo8*'_') | v) & valid
		s := (eqBytes(v, ' ') | eqBytes(v, '\t')) & valid
		b := ((w ^ (w<<8 | pw)) | (s ^ (s<<8 | ps))) & valid
		if i == 0 {
			b &^= 0x80
		}
		pw, ps = w>>56, s>>56
		for b != 0 {
			out[t&255] = tok(i+tz8(b), Class(b&7))
			t++
			b &= b - 1
		}
		if rem <= 8 {
			break
		}
		i += 8
	}
	out[t&255] = tok(n, Text)
	return t + 1
}

func BenchmarkFloorBitmap(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	var out [256]Token
	acc := 0
	b.ResetTimer()
	for b.Loop() {
		for _, f := range fs {
			for _, line := range f.lines {
				acc += bitmapRuns(line, &out)
			}
		}
	}
	floorSink = uint32(acc)
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/line")
}

func TestTokenCounts(t *testing.T) {
	if os.Getenv("GLINT_BENCH") == "" {
		t.Skip("GLINT_BENCH not set")
	}
	fs, n, size := loadBench(t)
	var g, w, bm int
	toks := make([]Token, 0, 256)
	for _, f := range fs {
		var st State
		for _, line := range f.lines {
			st, toks = f.l.Line(st, line, toks[:0])
			g += len(toks)
			w += len(wideRuns(line, toks[:0]))
			var out [256]Token
			bm += bitmapRuns(line, &out)
		}
	}
	t.Logf("COUNTS lines=%d bytes/line=%.1f glint=%.2f words=%.2f runs=%.2f", n, float64(size)/float64(n), float64(g)/float64(n), float64(w)/float64(n), float64(bm)/float64(n))
}

// BenchmarkFloorWide steps over runs of spaces and of identifier bytes
// eight bytes at a time and writes one token per run: the floor of a
// SWAR scanner.
func BenchmarkFloorWide(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	toks := make([]Token, 0, 256)
	for b.Loop() {
		for _, x := range fs {
			for _, line := range x.lines {
				toks = toks[:0]
				toks = wideRuns(line, toks)
			}
		}
	}
	perLine(b, n)
}

// BenchmarkFloorWords also writes one token per run of one byte class: the
// least a scanner that emits tokens can do.
func BenchmarkFloorWords(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	toks := make([]Token, 0, 256)
	for b.Loop() {
		for _, x := range fs {
			for _, line := range x.lines {
				toks = toks[:0]
				if len(line) == 0 {
					continue
				}
				prev := floorClass[line[0]]
				for i := 1; i < len(line); i++ {
					c := floorClass[line[i]]
					if c != prev {
						toks = append(toks, tok(i, Class(prev)))
						prev = c
					}
				}
				toks = append(toks, tok(len(line), Class(prev)))
			}
		}
	}
	perLine(b, n)
}
