// Package oneline makes a string fit a one-line message that leaves a pane:
// an agent's reason on a rail row, an approval line, an alert. It redacts what
// looks like a secret, collapses white space and clips to MaxMessage runes.
package oneline

import (
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

// MaxMessage is the longest message a hook reports, in runes. The message is
// a one-line reason on a rail row and in an alert, not a log.
const MaxMessage = 100

var (
	secretPatternsOnce sync.Once
	secretPatternsVal  []secretPattern
)

func secretPatterns() []secretPattern {
	secretPatternsOnce.Do(func() {
		secretPatternsVal = []secretPattern{
			{regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|PASSWD|API_?KEY|ACCESS_?KEY|PRIVATE_?KEY|CREDENTIALS?|AUTH)[A-Z0-9_]*)=` + secretValue), "$1=***"},
			{regexp.MustCompile(`(?i)(--?(?:token|password|passwd|secret|api-?key|auth)[= ])` + secretValue), "$1***"},
			{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "$1 ***"},
			{regexp.MustCompile(`://[^/\s:@]+:[^/\s@]+@`), "://***@"},
		}
	})
	return secretPatternsVal
}

const secretValue = `(?:"[^"$\x60;&|\n]*(?:"|$)\S*|'[^'$\x60;&|\n]*(?:'|$)\S*|\S+)`

type secretPattern struct {
	re   *regexp.Regexp
	repl string
}

var longRun = lazyre.New(`[A-Za-z0-9+=_-]{32,}`)

func keyLike(s string) bool {
	return strings.ContainsAny(s, "0123456789") &&
		strings.IndexFunc(s, func(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }) >= 0
}

// Redact replaces what looks like a secret in s.
func Redact(s string) string {
	for _, p := range secretPatterns() {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return longRun().ReplaceAllStringFunc(s, func(run string) string {
		if keyLike(run) {
			return "***"
		}
		return run
	})
}

// Clip makes s fit a one-line message: secrets redacted, whitespace collapsed
// to single spaces, and at most MaxMessage runes, ending in "..." when cut.
// The cut falls at a space when there is one in the last third, so no word
// is left half shown.
//
// Only the start of a long s is read. What a secret pattern matches does not
// change the word before it, and a quoted secret that the read cuts is hidden
// to the end of what was read.
func Clip(s string) string {
	for n := clipRead; n < len(s); n *= 4 {
		end := strings.IndexAny(s[n:], " \t\n\f\r")
		if end < 0 {
			break
		}
		if line := redactedLine(s[:n+end]); utf8.RuneCountInString(line) > MaxMessage {
			return clipLine(line)
		}
	}
	return clipLine(redactedLine(s))
}

const clipRead = 256

func redactedLine(s string) string {
	return strings.Join(strings.Fields(Redact(s)), " ")
}

func clipLine(s string) string {
	if utf8.RuneCountInString(s) <= MaxMessage {
		return s
	}
	r := []rune(s)[:MaxMessage-3]
	if next := []rune(s)[MaxMessage-3]; next != ' ' {
		for i := len(r) - 1; i >= len(r)*2/3; i-- {
			if r[i] == ' ' {
				r = r[:i]
				break
			}
		}
	}
	return strings.TrimRight(strings.TrimSpace(string(r)), ",;:") + "..."
}

// Clipped reports whether s reads as a line Clip cut short: as long as Clip
// leaves one and ending in the dots it adds. A line that happens to end so is
// read as clipped too, which errs toward reading less into it.
func Clipped(s string) bool {
	return strings.HasSuffix(s, "...") && utf8.RuneCountInString(s) >= MaxMessage-1
}
