//go:build !windows && !js

package session

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestListSessionsWithUnreadLogFIFO(t *testing.T) {
	_, sp := startTestDaemon(t)
	client := dialVerb(t, sp)
	result(t, callVerb(t, client, "list-sessions", nil))
	path := filepath.Join(t.TempDir(), "log")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	opened := make(chan struct{})
	go func() {
		openDaemonLogFile(path)
		close(opened)
	}()
	defer func() {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		<-opened
		closeDaemonLogFile()
	}()
	select {
	case <-opened:
	case <-time.After(time.Second):
		t.Fatal("opening the log waited for a reader")
	}
	LogBasic("the log file has no reader")
	start := time.Now()
	result(t, callVerb(t, client, "list-sessions", nil))
	if elapsed := time.Since(start); elapsed >= 50*time.Millisecond {
		t.Fatalf("list-sessions took %v with no reader", elapsed)
	}
}
