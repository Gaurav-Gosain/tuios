package phone

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestACommandInColorsIsWhole: the colors change no word of a command, keep the
// indentation of each line, and give a script in a heredoc its own language.
func TestACommandInColorsIsWhole(t *testing.T) {
	const cmd = "cd web && python3 - <<'EOF'\nfor x in range(3):\n\tprint(\"é ok\", x)  # say it\nEOF\nrm -rf ./out | tee log"
	text := func(l []ui.Span) string {
		var b strings.Builder
		for _, sp := range l {
			b.WriteString(sp.Text)
		}
		return b.String()
	}
	want := strings.ReplaceAll(cmd, "\t", "        ")
	if got := text(commandText(cmd)); got != want {
		t.Errorf("the command shows as %q, not %q", got, want)
	}
	lines := commandSpans(cmd)
	if len(lines) != 5 {
		t.Fatalf("%d lines, not 5", len(lines))
	}
	if got := text(lines[2]); got != "        print(\"é ok\", x)  # say it" {
		t.Errorf("the line of the script is %q", got)
	}
	if len(lines[1]) < 3 || len(lines[0]) < 3 {
		t.Errorf("a line has one color: %v", lines[:2])
	}
	for _, plain := range []string{"", "\n", "ls"} {
		if got := text(commandText(plain)); got != strings.TrimRight(plain, "\n") {
			t.Errorf("%q shows as %q", plain, got)
		}
	}
}
