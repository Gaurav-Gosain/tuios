package session

import (
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
)

var secretParts = []string{
	"token", "Tokens", "SECRET", "secrets", "password", "passwd", "PassWd", "credential", "credentials",
	"api", "access", "private", "key", "Keys", "api_key", "API-KEY", "accesskey", "private-keys", "bearer", "Bearer",
	"b", "s", "S", "x", "my_", "9", "_", "-", ".", "/", "(", "word", "日本", string(rune(0xa0)), string(rune(0x17f)), string(rune(0x212a)),
	" ", "  ", "\n", "\t", "\r", "\f", "\v", "=", ":", " = ", ": ", ":=", "\"", "'", "\"a b\"", "'c d'", "value", "\\",
}

func TestHideSecretsMatchesThePattern(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	hidden := 0
	for n := range 400_000 {
		var b strings.Builder
		for range 1 + r.IntN(12) {
			b.WriteString(secretParts[r.IntN(len(secretParts))])
		}
		s := b.String()
		want := secretAnywhere().ReplaceAllString(s, "${1}[redacted]")
		if want != s {
			hidden++
		}
		if got := hideSecrets(s); got != want {
			t.Fatalf("text %d %q\n got %q\nwant %q", n, s, got, want)
		}
	}
	if hidden < 40_000 {
		t.Fatalf("only %d texts held a secret, so the comparison says little", hidden)
	}
}

func TestHideSecretsDoesNotRetainLargeInput(t *testing.T) {
	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	keep := make([]string, 0, 4)
	for range 4 {
		s := "token=" + strings.Repeat("x", 4<<20)
		got := hideSecrets(s)
		if got != "token=[redacted]" {
			t.Fatalf("got %q, want token=[redacted]", got)
		}
		keep = append(keep, got)
	}

	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(keep)

	if after.HeapAlloc > before.HeapAlloc && after.HeapAlloc-before.HeapAlloc > 2<<20 {
		t.Fatalf("retained %d bytes for 4 small redacted strings", after.HeapAlloc-before.HeapAlloc)
	}
}

func BenchmarkHideSecrets(b *testing.B) {
	for name, line := range map[string]string{
		"key":    "the key idea is that some words of an answer that a person reads\n",
		"token":  "set API_TOKEN=abc in the env and then run the program again now\n",
		"code":   "func (s *Session) keyFor(token string) (string, error) { return s.keys[token], nil }\n",
		"bearer": "bearer",
		"equals": "=",
	} {
		s := strings.Repeat(line, 30_000/len(line)+1)
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				hideSecrets(s)
			}
		})
	}
}
