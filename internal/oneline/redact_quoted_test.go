package oneline

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestRedactHidesAQuotedSecretWithSpaces(t *testing.T) {
	for in, want := range map[string]string{
		`PASSWORD="two words" make`:          `PASSWORD=*** make`,
		`API_KEY='one two three' run`:        `API_KEY=*** run`,
		`x --password "two words" -v`:        `x --password *** -v`,
		`x --token='a b'c -v`:                `x --token=*** -v`,
		`PASSWORD="never closed here`:        `PASSWORD=***`,
		`TOKEN=plain next`:                   `TOKEN=*** next`,
		`TOKEN= next`:                        `TOKEN= next`,
		`TOKEN="$(rm -rf /tmp/x)" ls`:        `TOKEN=*** -rf /tmp/x)" ls`,
		`echo "TOKEN="; rm -rf "x"`:          `echo "TOKEN=*** rm -rf "x"`,
		`echo "TOKEN=abc"; rm -rf "x"`:       `echo "TOKEN=*** rm -rf "x"`,
		`echo 'AUTH=' && rm -rf 'x'`:         `echo 'AUTH=*** && rm -rf 'x'`,
		"echo 'AUTH=\nrm -rf x\necho 'done'": "echo 'AUTH=\nrm -rf x\necho 'done'",
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClipOfQuotedSecretsReadsLikeTheWholeText(t *testing.T) {
	parts := []string{`PASSWORD="`, `TOKEN='`, `"`, `'`, `;`, `$x`, "two words ", "a ", " ", "\n", "--token ", "make ", strings.Repeat("ab ", 20)}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range 5 + rng.IntN(60) {
			b.WriteString(parts[rng.IntN(len(parts))])
		}
		if s := b.String(); Clip(s) != clipLine(redactedLine(s)) {
			t.Fatalf("Clip(%q)\n got %q\nwant %q", s, Clip(s), clipLine(redactedLine(s)))
		}
	}
}
