//go:build unix

package session

import (
	"context"
	"regexp"
	"testing"
	"time"
)

// TestWaitForNewOutputKeepsTheWordItCut waits for a word that the pane only
// prints inside a longer one. The wait keeps the end of the output, and the cut
// lands right before the word, which then looks like the start of the output.
func TestWaitForNewOutputKeepsTheWordItCut(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	pty, err := sess.createPTY(80, 24, ptySpawn{windowID: "w-new", command: []string{"/bin/sh", "-c",
		"read go; printf xOK; head -c 65534 /dev/zero | tr '\\0' x; exec sleep 600"}})
	if err != nil {
		t.Fatalf("createPTY: %v", err)
	}
	seen := pty.addOutputTap()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan *verbError, 1)
	go func() {
		_, verr := d.waitWindowOutput(ctx, sess, pty, "w-new", regexp.MustCompile(`\bOK`), false, true)
		done <- verr
	}()
	waitForSubscribers(t, d, 1)
	if _, err := pty.Write([]byte("\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	verr := <-done
	if n := len(seen.take()); n < 65537 {
		t.Fatalf("the pane printed %d bytes before the timeout, want 65537", n)
	}
	if verr == nil {
		t.Fatal("the wait matched OK inside xOK")
	}
}
