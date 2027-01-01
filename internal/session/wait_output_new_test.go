package session

import (
	"bytes"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

var newOutputPatterns = []string{
	"done", "BUILD OK", "(?i)done|error", "exit [0-9]+$", "(?m)^\\$ $", "(?m)^done$", "^done", "\\Adone", "done\\z",
	"\\bdone\\b", "\\Bone", "a.*b", "a[^b]*b", "a\\s+b", "(?s)a.*b", "a\nb", "a\n\nb", "a\nbb", "a\nx.*b", "a\nx+ *done", "do.*ne", "x+done", "(?i)err.*k\\s+a", "(?m)^a.*b$", "(a\n)+b", "a{2,3}b", "(ab|b){0,4}\n", "日.本", "\\r", "x*", "[^a]$", "k",
}

var newOutputParts = []string{
	"done", "do", "ne", "error", "ERR", "or", "BUILD", " OK", "exit ", "1", "42", "$ ", "a", "b", "aa", "x", "k", " ", "日", "本", "\xe6", "\x97\xa5", "\xff",
	"\n", "\n", "\r\n", "\r\n", "\r", "\t", "\x1b", "\x1b[", "\x1b[2K", "\x1b[38;5;12m", "m", "\x1b]0;a done b", "\a", "\x1b\\", "\x1bP", "\x1b_G", "\x9b", "\x18",
	"some longer words that fill the line up a little", "\r\x1b[2K* working on it (12s)",
}

func fullNewOutput(re *regexp.Regexp, keep int) func([]byte) bool {
	var carry []byte
	return func(data []byte) bool {
		carry = append(carry, data...)
		if re.MatchString(newOutputText(carry)) {
			return true
		}
		if cut := len(carry) - keep; cut > 0 {
			if i := bytes.IndexByte(carry[cut:], '\n'); i >= 0 {
				cut += i + 1
			}
			carry = append([]byte(nil), carry[cut:]...)
		}
		return false
	}
}

// TestNewOutputMatchesLikeAFullRead compares each check with one that reads all
// of the kept output. That one can match text that its own cut exposed, such as
// a window title that lost its start. Such a match is not in the whole output,
// and the short check may miss it.
func TestNewOutputMatchesLikeAFullRead(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	matched, short := 0, 0
	for round := range 12_000 {
		pattern := newOutputPatterns[round%len(newOutputPatterns)]
		re := regexp.MustCompile(pattern)
		keep := []int{150, 600, newOutputCarry}[r.IntN(3)]
		out, full := newNewOutput(re), fullNewOutput(re, keep)
		out.keep = keep
		parts := make([]string, 3+r.IntN(len(newOutputParts)-3))
		for i := range parts {
			parts[i] = newOutputParts[r.IntN(len(newOutputParts))]
		}
		var log []string
		for range 60 {
			var b strings.Builder
			for range r.IntN(8) {
				b.WriteString(parts[r.IntN(len(parts))])
			}
			log = append(log, b.String())
			got, want := out.match([]byte(b.String())), full([]byte(b.String()))
			if got != want && (got || re.MatchString(newOutputText([]byte(strings.Join(log, ""))))) {
				t.Fatalf("round %d, pattern %q, keep %d: got %v, want %v after %q", round, pattern, keep, got, want, log)
			}
			if got != want {
				break
			}
			if out.from > 0 {
				short++
			}
			if want {
				matched++
				break
			}
		}
	}
	if matched < 3000 || short < 50_000 {
		t.Fatalf("%d waits matched and %d checks were short, so the comparison says little", matched, short)
	}
}

func TestNewOutputReadsOnlyTheEnd(t *testing.T) {
	for _, pattern := range []string{"BUILD OK", "(?i)done!|error", "exit [0-9]+$", "(?m)^\\$ $", "FAIL.*timeout"} {
		for name, line := range map[string]string{"log": "\x1b[32mINFO\x1b[0m handler finished a request in 12ms\r\n", "spinner": "\r\x1b[2K\x1b[38;5;12m*\x1b[0m working (12s)"} {
			out := newNewOutput(regexp.MustCompile(pattern))
			out.match(bytes.Repeat([]byte(line), 2*newOutputCarry/len(line)))
			for range 3 {
				out.match([]byte(line))
			}
			if left := len(out.carry) - out.from; left > 1024 && (name == "log" || !strings.ContainsAny(pattern, "*+")) {
				t.Errorf("%s, %q: the next check reads %d bytes", name, pattern, left)
			}
		}
	}
}

func BenchmarkNewOutput(b *testing.B) {
	for name, line := range map[string]string{"log": "\x1b[32mINFO\x1b[0m handler finished a request in 12ms\r\n", "spinner": "\r\x1b[2K\x1b[38;5;12m*\x1b[0m working (12s)"} {
		for _, pattern := range []string{"BUILD OK", "(?i)done|error"} {
			re := regexp.MustCompile(pattern)
			for how, match := range map[string]func([]byte) bool{"end": newNewOutput(re).match, "full": fullNewOutput(re, newOutputCarry)} {
				match(bytes.Repeat([]byte(line), 2*newOutputCarry/len(line)))
				b.Run(name+"/"+pattern+"/"+how, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if match([]byte(line)) {
							b.Fatal("matched")
						}
					}
				})
			}
		}
	}
}

func TestNewOutputAcrossTitleChange(t *testing.T) {
	out := newNewOutput(regexp.MustCompile("exit"))
	a := "ex\x1b]0;" + strings.Repeat("a", 100) + "\a"
	if out.match([]byte(a)) || !out.match([]byte("it")) {
		t.Fatalf("The wait missed %q across a title change", newOutputText([]byte(a+"it")))
	}
}
