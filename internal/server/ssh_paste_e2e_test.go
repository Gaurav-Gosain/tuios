package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A paste whose start marker and a 4-byte character are split across reads
// reaches the pane over SSH as one paste. Its kitty Ctrl+C stays text, so
// read gets the whole line and is not interrupted.
func TestASplitPasteOverSSHStaysAPaste(t *testing.T) {
	run := startSSHExitRun(t, "split-paste")
	term, stdin := openReleaseTerm(t, run.client, run.name)
	term.waitForOutput(t, 15*time.Second, "the client never painted a frame")
	waitForPaneCursor(t, term, 15*time.Second)

	out := filepath.Join(t.TempDir(), "line")
	ready := time.Now().Add(30 * time.Second)
	for !strings.Contains(term.text(), "ready-2") {
		if time.Now().After(ready) {
			t.Fatalf("the shell never printed ready-2\n--- last output ---\n%s", tailPrintable(term.text()))
		}
		typeLine(t, stdin, "\x15echo ready-$((1+1))")
		retry := time.Now().Add(3 * time.Second)
		for time.Now().Before(retry) && !strings.Contains(term.text(), "ready-2") {
			time.Sleep(20 * time.Millisecond)
		}
	}
	typeLine(t, stdin, "read -r line; printf '%s' \"$line\" > "+out)
	time.Sleep(300 * time.Millisecond)
	for _, part := range splitPaste {
		if _, err := stdin.Write([]byte(part)); err != nil {
			t.Fatalf("write %q: %v", part, err)
		}
		time.Sleep(120 * time.Millisecond)
	}
	typeLine(t, stdin, "")

	var got []byte
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
			got = b
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if string(got) != splitPasteText {
		t.Fatalf("read got %q, want %q\n--- last output ---\n%s", got, splitPasteText, tailPrintable(term.text()))
	}
}

var splitPaste = []string{"\x1b[20", "0~A\x1b[99;5uB\xf0\x9f", "\x98\x80C\x1b[201~"}

const splitPasteText = "A[99;5uB\xf0\x9f\x98\x80C"
