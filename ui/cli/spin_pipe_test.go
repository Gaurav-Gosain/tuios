//go:build unix

package cli

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

func TestSpinCancelWithInheritedOutput(t *testing.T) {
	input, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer release.Close()
	ready, started, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	defer started.Close()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	cmd := spinCommand(ctx, []string{"sh", "-c", "cat <&3 & echo x >&4; wait"})
	cmd.ExtraFiles = []*os.File{input, started}
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if err := ready.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := ready.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Kit still waits for the child to close the output pipe.")
	}
}
