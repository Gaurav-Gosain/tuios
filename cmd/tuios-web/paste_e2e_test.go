package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A paste whose start marker and a 4-byte character are split across
// websocket messages reaches the pane as one paste. Its kitty Ctrl+C stays
// text, so read gets the whole line and is not interrupted.
func TestASplitPasteFromTheBrowserStaysAPaste(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test drives a POSIX shell")
	}
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "tuios", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[startup]\nopen_default_window = true\nstart_in_terminal_mode = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(cfg) })
	d := startWebDaemon(t)
	run := dialWebRun(t, d, serveWeb(t, "web-split-paste"), "web-split-paste", nil)

	send := func(s string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := run.conn.Write(ctx, websocket.MessageBinary, append([]byte{'0'}, s...)); err != nil {
			t.Fatalf("send %q: %v", s, err)
		}
	}
	out := filepath.Join(t.TempDir(), "line")
	ready := time.Now().Add(30 * time.Second)
	for !strings.Contains(run.text(), "ready-2") {
		if time.Now().After(ready) {
			t.Fatalf("the shell never printed ready-2\n--- last output ---\n%s", printable(run.text()))
		}
		send("\x15echo ready-$((1+1))\r")
		retry := time.Now().Add(3 * time.Second)
		for time.Now().Before(retry) && !strings.Contains(run.text(), "ready-2") {
			time.Sleep(20 * time.Millisecond)
		}
	}
	send("read -r line; printf '%s' \"$line\" > " + out + "\r")
	time.Sleep(300 * time.Millisecond)
	for _, part := range []string{"\x1b[20", "0~A\x1b[99;5uB\xf0\x9f", "\x98\x80C\x1b[201~"} {
		send(part)
		time.Sleep(120 * time.Millisecond)
	}
	send("\r")

	const want = "A[99;5uB\xf0\x9f\x98\x80C"
	var got []byte
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
			got = b
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if string(got) != want {
		t.Fatalf("read got %q, want %q\n--- last output ---\n%s", got, want, printable(run.text()))
	}
}
