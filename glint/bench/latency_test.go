package bench

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/chroma/v2"
	"samouly.fun/twig/crayon"
	"tuios.dev/glint"
)

// best runs f n times and returns the fastest run.
func best(n int, f func()) time.Duration {
	b := time.Duration(1 << 62)
	for range n {
		t0 := time.Now()
		f()
		b = min(b, time.Since(t0))
	}
	return b
}

func langLines(lang string, n int) (string, []string) {
	paths, _ := filepath.Glob(filepath.Join(corpus, lang, "[0-9]*"))
	var all []string
	var path string
	for _, p := range paths {
		if strings.HasSuffix(p, ".ref") {
			continue
		}
		data, _ := os.ReadFile(p)
		if path == "" {
			path = p
		}
		all = append(all, strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")...)
	}
	out := make([]string, 0, n)
	for len(out) < n {
		out = append(out, all[:min(len(all), n-len(out))]...)
	}
	return path, out
}

func chromaRun(l chroma.Lexer, lines []string) int {
	it, err := l.Tokenise(nil, strings.Join(lines, "\n")+"\n")
	if err != nil {
		return 0
	}
	k := 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		k += strings.Count(tok.Value, "\n") + 1
	}
	return k
}

func crayonRun(l *crayon.Language, lines []string) int {
	s := crayon.NewScanner(l)
	var spans []crayon.Span
	k := 0
	for _, line := range lines {
		spans = s.ScanLine(spans[:0], line)
		k += len(spans)
	}
	return k
}

func glintRun(l glint.Lang, lines []string) int {
	var st glint.State
	var toks []glint.Token
	k := 0
	for _, line := range lines {
		st, toks = l.Line(st, line, toks[:0])
		k += len(toks)
	}
	return k
}

func us(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d.Nanoseconds())/1e3) }

// TestLatency prints the time to the first frame of a 10k line file (the
// 60 line viewport, and the whole file) and the per-frame cost of a code
// block that grows by one line a frame up to 300 lines.
func TestLatency(t *testing.T) {
	if os.Getenv("LATENCY") == "" {
		t.Skip("LATENCY not set")
	}
	const view, total, grow = 60, 10000, 300
	t.Log("lang  KB | view us: chroma crayon glint | whole us: chroma crayon glint glint8 | grow frame us at 300: chroma(rehighlight) crayon glint(new line, mean) | grow sum ms: chroma crayon glint")
	for _, lang := range []string{"go", "rust", "python", "javascript", "typescript", "tsx", "bash", "json", "yaml", "toml", "markdown"} {
		path, lines := langLines(lang, total)
		f := file{path: path, lines: lines}
		cl := chromaLexer(f)
		kl := crayon.Detect(path, lines[0])
		gl := glint.Detect(path, lines[0])
		text := strings.Join(lines, "\n") + "\n"
		row := fmt.Sprintf("%-10s %4d |", lang, len(text)>>10)
		const n = 5
		row += " " + us(best(n, func() { chromaRun(cl, lines[:view]) }))
		row += " " + us(best(n, func() { crayonRun(kl, lines[:view]) }))
		row += " " + us(best(n, func() { glintRun(gl, lines[:view]) })) + " |"
		row += " " + us(best(3, func() { chromaRun(cl, lines) }))
		row += " " + us(best(n, func() { crayonRun(kl, lines) }))
		row += " " + us(best(n, func() { glintRun(gl, lines) }))
		var d glint.Doc
		row += " " + us(best(n, func() { gl.TextParallel(glint.State{}, text, &d, 8) })) + " |"
		// A growing block: chroma has no line state, so each frame
		// tokenises the block again. crayon and glint keep the state at
		// the last line and scan only the new line.
		blk := lines[:grow]
		var csum, ksum, gsum, clast, klast, glast time.Duration
		ks := crayon.NewScanner(kl)
		var spans []crayon.Span
		var st glint.State
		var toks []glint.Token
		for i := 1; i <= grow; i++ {
			clast = best(1, func() { chromaRun(cl, blk[:i]) })
			klast = best(1, func() { spans = ks.ScanLine(spans[:0], blk[i-1]) })
			glast = best(1, func() { st, toks = gl.Line(st, blk[i-1], toks[:0]) })
			csum += clast
			ksum += klast
			gsum += glast
		}
		// The incremental sums are one scan of the block, best of 5, so
		// a preempted frame does not count.
		ksum = best(5, func() { crayonRun(kl, blk) })
		gsum = best(5, func() { glintRun(gl, blk) })
		_, _ = klast, glast
		row += fmt.Sprintf(" %s %.1f %.1f | %.1f %.3f %.3f", us(clast), float64(ksum.Nanoseconds())/1e3/grow, float64(gsum.Nanoseconds())/1e3/grow,
			float64(csum.Nanoseconds())/1e6, float64(ksum.Nanoseconds())/1e6, float64(gsum.Nanoseconds())/1e6)
		t.Log(row)
	}
}
