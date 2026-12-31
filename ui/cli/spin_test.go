package cli

import (
	"context"
	"os/exec"
	"testing"
)

func TestSpinInterruptedHost(t *testing.T) {
	done := make(chan error, 1)
	called := false
	stop := func() { called = true; done <- context.Canceled }
	if code := spinExit(done, stop, true); code != Cancel || !called || len(done) != 0 {
		t.Fatalf("exit %d, canceled %v, results left %d", code, called, len(done))
	}
	done <- exec.ErrNotFound
	if code := spinExit(done, stop, false); code != 127 {
		t.Fatal(code)
	}
}
