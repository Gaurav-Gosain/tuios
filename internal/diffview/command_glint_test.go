//go:build !js && !nochroma && !chroma

package diffview

import (
	"strings"
	"testing"
)

func TestCommandSpans(t *testing.T) {
	for _, sep := range []string{"\n", "␊", " "} {
		s := strings.Join([]string{"cat > out.json <<'END'", `{"id": 42}`, "END"}, sep)
		var number bool
		for _, sp := range CommandSpans(s) {
			if sp.Class == Number && s[sp.Start:sp.End] == "42" {
				number = true
			}
		}
		if !number {
			t.Fatalf("%q has no highlighted number", s)
		}
	}
}
