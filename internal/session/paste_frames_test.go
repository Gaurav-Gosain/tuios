//go:build linux || darwin

package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestADaemonFramesAPasteByItsOwnViewOfThePane sends a framed paste to a
// pane twice: once while cat reads it with bracketed paste off, and once
// after the pane turned the mode on. The daemon must take the markers off
// the first and keep them on the second, whatever the client thought.
//
// Negative control: without pasteForPane in handleInput, cat gets the
// markers as typed keys in the first case.
func TestADaemonFramesAPasteByItsOwnViewOfThePane(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "frames")
	ptyID := sess.ListPTYIDs()[0]
	pty := sess.GetPTY(ptyID)

	c := NewTUIClient()
	if err := c.Connect("test", 80, 24); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.AttachSession("frames", false, 80, 24); err != nil {
		t.Fatalf("attach: %v", err)
	}
	c.StartReadLoop()
	if !c.HasFeature(FeaturePasteFrames) {
		t.Fatalf("the daemon and the client did not agree on %s", FeaturePasteFrames)
	}

	dir := t.TempDir()
	for _, tc := range []struct {
		name, setup string
		on          bool
		want        string
	}{
		{"off", "", false, "hello\n"},
		{"on", "printf '\\033[?2004h'; ", true, "\x1b[200~hello\x1b[201~\n"},
	} {
		out := filepath.Join(dir, tc.name)
		waitForQuiet(t, pty, 200*time.Millisecond, 5*time.Second)
		if _, err := pty.Write([]byte("stty -echo; " + tc.setup + "cat > " + out + "\r")); err != nil {
			t.Fatalf("start cat: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, err := os.Stat(out)
			if err == nil && pty.BracketedPasteOn() == tc.on {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: cat never started with bracketed paste %v", tc.name, tc.on)
			}
			time.Sleep(10 * time.Millisecond)
		}
		waitForQuiet(t, pty, 100*time.Millisecond, 5*time.Second)
		if err := c.WritePTY(ptyID, []byte("\x1b[200~hello\x1b[201~")); err != nil {
			t.Fatalf("%s: paste: %v", tc.name, err)
		}
		if err := c.WritePTY(ptyID, []byte("\r\x04")); err != nil {
			t.Fatalf("%s: end cat: %v", tc.name, err)
		}
		deadline = time.Now().Add(5 * time.Second)
		var got string
		for {
			b, _ := os.ReadFile(out)
			got = string(b)
			if strings.HasSuffix(got, "\n") || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got != tc.want {
			t.Errorf("bracketed paste %v: cat read %q, want %q", tc.on, got, tc.want)
		}
		if _, err := pty.Write([]byte("printf '\\033[?2004l'; stty echo\r")); err != nil {
			t.Fatalf("reset: %v", err)
		}
	}
}

func TestPasteForPane(t *testing.T) {
	for _, tc := range []struct {
		in   string
		on   bool
		want string
	}{
		{"\x1b[200~a\rb\x1b[201~", false, "a\rb"},
		{"\x1b[200~a\rb\x1b[201~", true, "\x1b[200~a\rb\x1b[201~"},
		{"\x1b[200~\x1b[201~", false, ""},
		{"x\x1b[200~a\x1b[201~", false, "x\x1b[200~a\x1b[201~"},
		{"\x1b[200~a\x1b[201~\x1b[200~b\x1b[201~", false, "\x1b[200~a\x1b[201~\x1b[200~b\x1b[201~"},
		{"abc", false, "abc"},
	} {
		if got := string(pasteForPane([]byte(tc.in), tc.on)); got != tc.want {
			t.Errorf("%q on=%v: got %q, want %q", tc.in, tc.on, got, tc.want)
		}
	}
}
