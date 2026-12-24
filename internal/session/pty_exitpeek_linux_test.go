package session

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestForeignExitOnKernelWithoutPidfdFlags(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	opened := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		waitForeignPID(os.Getpid(), func(_ int, flags int) (int, error) {
			if flags != 0 {
				return -1, unix.EINVAL
			}
			close(opened)
			return unix.Dup(int(r.Fd()))
		})
	}()
	select {
	case <-opened:
	case <-done:
		t.Fatal("a kernel that rejects pidfd flags reported a live pane as exited")
	}
	if _, err := w.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the pane did not exit after the descriptor became readable")
	}
}
