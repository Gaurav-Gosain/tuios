package session

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"tuios.dev/vt"
)

var outputTailPatterns = []string{
	"BUILD OK", "(?i)build (ok|failed)", `\bfail\b`, `ok$`, `(?m)^ok$`, `(?m)^build`, `x{3}y?z`,
	`build\s+ok`, `ok\s*\n\s*build`, "ok\nfail", `(ok\s){2}fail`, `fail\s+ok\s+build`, `\s{3,}build\s+fail`, `[ \n]+zz`,
	`^build`, `(?s)ok.*zz`, `fail[^x]*zz`, `(ok\s+)+zz`, `\Aok`, `zz\W+ok`,
}

func TestOutputTailCoverage(t *testing.T) {
	for pattern, want := range map[string]outputTail{
		"BUILD OK":             {partial: true},
		"(?i)a|b.*c":           {partial: true},
		`ok$`:                  {partial: true},
		`tests:\s+\d+`:         {partial: true, spaces: 1},
		"a\nb\nc":              {partial: true, spaces: 2},
		`(a\s){3}`:             {partial: true, spaces: 3},
		`(a\s)+`:               {},
		`^ok`:                  {},
		`(?s)a.b`:              {},
		`a[^b]c`:               {},
		`a\Wc`:                 {},
		`(a\n){1000}`:          {},
		`(?m)^ok$`:             {partial: true},
		`(\s|\n)*done`:         {partial: true, spaces: 1},
		`error:[ \t]+[a-z\d]+`: {partial: true},
	} {
		if got := *newOutputTail(pattern); got != want {
			t.Errorf("%q: partial %v with %d line crossings, want %v with %d", pattern, got.partial, got.spaces, want.partial, want.spaces)
		}
	}
}

// TestOutputTailMatchesFullCapture holds a wait's partial checks to the full
// capture: over random output, resizes, clears and screen switches, a wait
// that has not matched yet gives the same answer from both.
func TestOutputTailMatchesFullCapture(t *testing.T) {
	words := []string{"ok", "build", "fail", "BUILD OK", "zz", "xxx", "xxxz", " ", "   ", "a", "wörld", "世界"}
	matched, partial := map[string]int{}, 0
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 7))
		limit := []int{5, 12, 200}[r.IntN(3)]
		p := &PTY{terminal: vt.NewWithScrollback(12+r.IntN(20), 3+r.IntN(4), limit)}
		type wait struct {
			re   *regexp.Regexp
			tail *outputTail
		}
		var waits []wait
		for _, s := range outputTailPatterns {
			waits = append(waits, wait{regexp.MustCompile(s), newOutputTail(s)})
		}
		for step := range 60 {
			var b strings.Builder
			for range r.IntN(6) {
				for range r.IntN(3) {
					b.WriteString(words[r.IntN(len(words))])
					if r.IntN(2) == 0 {
						b.WriteByte(' ')
					}
				}
				if r.IntN(5) > 0 {
					b.WriteString("\r\n")
				}
			}
			switch r.IntN(24) {
			case 0:
				b.WriteString("\x1b[3J")
			case 1:
				b.WriteString("\x1b[2J\x1b[H")
			case 2:
				b.WriteString("\x1b[?1049h")
			case 3:
				b.WriteString("\x1b[?1049l")
			case 4:
				b.WriteString("\x1b[A\x1b[2K")
			case 5:
				b.WriteString("\x1bc")
			case 6, 7:
				p.terminal.Resize(8+r.IntN(30), 2+r.IntN(8))
				p.vtResizes++
			}
			_, _ = p.terminal.Write([]byte(b.String()))
			if r.IntN(3) == 0 {
				continue
			}
			full, _, _ := p.capturePlainAt(true)
			kept := waits[:0]
			for _, w := range waits {
				content, _, _ := p.capturePlainTail(w.tail)
				if len(content) < len(full) {
					partial++
				}
				want, got := w.re.MatchString(full), w.re.MatchString(content)
				if got != want {
					t.Fatalf("seed %d step %d: %q matched %v from the new rows and %v from all of them\nnew: %q\nall: %q", seed, step, w.re, got, want, content, full)
				}
				if want {
					matched[w.re.String()]++
				} else {
					kept = append(kept, w)
				}
			}
			waits = kept
		}
	}
	if partial == 0 {
		t.Skip("this backend does not number its history")
	}
	for _, s := range outputTailPatterns {
		if matched[s] == 0 {
			t.Errorf("%q never matched, so the run says nothing about it", s)
		}
	}
}

// TestOutputTailReadsRowsAResizeTookBack edits a history row that a taller
// screen took back. The row then scrolls off again under its old number, so
// the number alone says that it was checked.
func TestOutputTailReadsRowsAResizeTookBack(t *testing.T) {
	p := &PTY{terminal: vt.NewWithScrollback(20, 4, 500)}
	rows := func(n int) {
		for i := range n {
			_, _ = fmt.Fprintf(p.terminal, "row %d\r\n", i)
		}
	}
	rows(30)
	tail := newOutputTail("BUILD OK")
	if content, _, _ := p.capturePlainTail(tail); strings.Contains(content, "BUILD OK") {
		t.Fatal("matched before the text was written")
	}
	p.terminal.Resize(20, 12)
	p.vtResizes++
	_, _ = p.terminal.Write([]byte("\x1b[HBUILD OK\x1b[12;1H"))
	rows(40)
	if content, _, _ := p.capturePlainTail(tail); !strings.Contains(content, "BUILD OK") {
		t.Fatal("the edited row was taken as checked")
	}
}

// BenchmarkWaitOutputCheck is one check of a pending wait-for window-output
// after a pane with a full history printed one line.
// TestOutputTailReadsTheWholeHistoryAgain makes a tail miss a row and requires
// the row back once the tail is old enough, and at once after forget, which
// the wait calls before it reports a timeout.
func TestOutputTailReadsTheWholeHistoryAgain(t *testing.T) {
	term := vt.NewWithScrollback(40, 4, 100)
	if _, numbered := term.ScrollbackBase(); !numbered {
		t.Skip("this terminal does not number its history, so each read goes over all of it")
	}
	_, _ = term.Write([]byte("needle\r\n" + strings.Repeat("hay\r\n", 20)))
	p := &PTY{terminal: term}
	tail := newOutputTail("needle")
	if !strings.Contains(tail.read(p), "needle") {
		t.Fatal("the first read has no needle")
	}
	if strings.Contains(tail.read(p), "needle") {
		t.Fatal("the second read went over the whole history")
	}
	tail.wholeAt = tail.wholeAt.Add(-outputTailWhole)
	if !strings.Contains(tail.read(p), "needle") {
		t.Fatal("an old tail did not read the whole history")
	}
	if strings.Contains(tail.read(p), "needle") {
		t.Fatal("the read after it went over the whole history again")
	}
	tail.forget()
	if !strings.Contains(tail.read(p), "needle") {
		t.Fatal("a forgotten tail did not read the whole history")
	}
}

// TestOutputTailKeepsTheLineBeforeAPicture has a match that starts on the
// last text line of the history, with a picture between it and the screen.
func TestOutputTailKeepsTheLineBeforeAPicture(t *testing.T) {
	term := vt.NewWithScrollback(20, 3, 100)
	_, _ = term.Write([]byte("BUILD\r\n"))
	term.PlaceImageMarkers(1, 1, 7, true)
	_, _ = term.Write([]byte("\r\n\r\n"))
	p := &PTY{terminal: term}
	re := regexp.MustCompile(`BUILD\s+OK`)
	tail := newOutputTail(re.String())
	if re.MatchString(tail.read(p)) {
		t.Fatal("matched before OK was written")
	}
	_, _ = term.Write([]byte("OK"))
	if full := p.captureContent(true, false); !re.MatchString(full) {
		t.Fatalf("the full capture does not match: %q", full)
	}
	if got := tail.read(p); !re.MatchString(got) {
		t.Fatalf("the check of the new rows does not match: %q", got)
	}
}

func BenchmarkWaitOutputCheck(b *testing.B) {
	for _, bc := range []struct{ name, pattern string }{
		{"literal", "BUILD OK"}, {"fold", "(?i)build (ok|failed)"}, {"space", `tests:\s+\d+ passed`}, {"any", `(?s)BUILD.*OK`},
	} {
		for _, path := range []string{"full", "tail"} {
			b.Run(bc.name+"/"+path, func(b *testing.B) {
				p := &PTY{terminal: vt.NewWithScrollback(120, 40, 10000)}
				line := func(i int) {
					_, _ = fmt.Fprintf(p.terminal, "%d src/internal/session/file_%d.go:42: compiled package github.com/example/project ok 0.%d s\r\n", i, i, i)
				}
				for i := range 12000 {
					line(i)
				}
				re, tail := regexp.MustCompile(bc.pattern), newOutputTail(bc.pattern)
				if path == "full" {
					tail = &outputTail{}
				}
				_, _, _ = p.capturePlainTail(tail)
				i := 0
				b.ReportAllocs()
				for b.Loop() {
					line(i)
					i++
					content, _, _ := p.capturePlainTail(tail)
					if re.MatchString(content) {
						b.Fatal("matched")
					}
				}
			})
		}
	}
}
