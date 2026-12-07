package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMarginScrollKeepsHistory: a program that pins a status line to the
// bottom row with a scroll region (apt, a progress bar under a log) scrolls
// the rows above it. Each row that leaves the top of that region goes to the
// scrollback, and the status row does not. The emulator stores those rows
// straight from the grid; this test holds what the scrollback gets.
//
// How this could pass wrongly, written down first:
//   - The pane could print too few lines to scroll at all. It prints 400
//     lines into a pane of fewer rows, and the first one must be in the
//     history.
//   - A line could be lost or stored twice. Every LOG line from 1 to 400
//     must be there exactly once, in order.
//   - The status row could leak into the history. At most one STATUS line,
//     the one on the screen, may be in the capture.
//   - The colours could be lost while the text stays. The --ansi capture
//     must keep the colour each LOG line was printed in.
//
// Negative control: with the scrollback push in screen.pushRows changed to
// store an empty line, the LOG lines are missing; with the style dropped, the
// colour check fails.
func TestMarginScrollKeepsHistory(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "marginhist"
	const lines = 400
	script := filepath.Join(base, "margin.sh")
	body := `rows=$(stty size | cut -d' ' -f1)
esc=$(printf '\033')
printf '\033[2J\033[1;%dr\033[1;1H' $((rows - 1))
i=1
while [ $i -le ` + fmt.Sprint(lines) + ` ]; do
  printf '\033[3%dmLOG%d\033[m tail text\r\n' $((i % 7 + 1)) $i
  printf '%s7\033[%d;1H\033[7mSTATUS %d\033[m\033[K%s8' "$esc" $rows $i "$esc"
  i=$((i + 1))
done
printf '\033[r\033[%d;1HMARGINDONE\n' $rows
`
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", sess, "-w", "0", "sh '"+script+"'\n"); err != nil {
		t.Fatalf("send-text: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "wait-for", "window-output", "-s", sess, "-w", "0", "--pattern", `MARGINDONE`, "--timeout", "20000"); err != nil {
		screen, _ := captureRun(t, base, sess, "0")
		t.Fatalf("the script never ended: %v: %s\n%s", err, out, screen)
	}

	plain, _ := captureRun(t, base, sess, "0", "--scrollback", "--lines", "0")
	logLine := regexp.MustCompile(`^LOG(\d+) tail text$`)
	next, status := 1, 0
	for l := range strings.Lines(plain) {
		l = strings.TrimRight(l, " \r\n")
		if strings.HasPrefix(l, "STATUS ") {
			status++
		}
		m := logLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if m[1] != fmt.Sprint(next) {
			t.Fatalf("ASSERTION: history line LOG%s where LOG%d was due; a line was lost, stored twice or moved:\n%s", m[1], next, plain)
		}
		next++
	}
	if next != lines+1 {
		t.Fatalf("ASSERTION: the history holds LOG1 to LOG%d, want LOG1 to LOG%d:\n%s", next-1, lines, plain)
	}
	if status > 1 {
		t.Fatalf("ASSERTION: %d STATUS lines in the capture; the pinned row went to the history:\n%s", status, plain)
	}

	styled, _ := captureRun(t, base, sess, "0", "--scrollback", "--lines", "0", "--ansi")
	for _, i := range []int{1, 2, 7, 200, lines} {
		color := i%7 + 1
		re := regexp.MustCompile(fmt.Sprintf(`\x1b\[(?:[0-9;]*;)?3%d(?:;[0-9;]*)?mLOG%d\b`, color, i))
		if !re.MatchString(styled) {
			t.Fatalf("ASSERTION: LOG%d lost its colour 3%d in the history:\n%q", i, color, styled)
		}
	}
}
