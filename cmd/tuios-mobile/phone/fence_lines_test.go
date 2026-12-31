package phone

import (
	"strings"
	"testing"
)

func TestFencedCodeLineBreaks(t *testing.T) {
	for _, sep := range []string{"\n", "\r", "\r\n"} {
		text := strings.Join([]string{"~~~go", "var n = 3", "~~~", "", "~~~js", "let x = 5", "~~~"}, sep)
		display, langs := plainFences(text)
		want := strings.Join([]string{"~~~", "var n = 3", "~~~", "", "~~~", "let x = 5", "~~~"}, sep)
		if display != want || langs[1] != "go" || langs[5] != "js" {
			t.Errorf("The display shows %q with languages %v.", display, langs)
		}
	}
}
