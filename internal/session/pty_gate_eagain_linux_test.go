//go:build linux

package session

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"golang.org/x/sys/unix"
)

// TestReadGateRetriesEAGAIN verifies that an EAGAIN from unix.Read on a
// non-blocking PTY master re-arms epoll instead of ending the read loop.
func TestReadGateRetriesEAGAIN(t *testing.T) {
	sess, _ := bareSessionWithWindow(t)
	w, err := sess.AddDaemonWindowWith(NewWindowOptions{
		Title:   "eagain",
		Command: []string{"/bin/sh", "-c", "echo first; while IFS= read -r line; do echo got:$line; done"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = sess.CloseDaemonWindow(w.ID, "") })
	pty := sess.GetPTY(w.PTYID)
	eventually(t, "initial output", 5*time.Second, func() bool {
		return strings.Contains(strings.Join(pty.tailText(5), " "), "first")
	})
	ptyspawn.ControlMaster(pty.pty, func(fd int) {
		fl, ferr := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		if ferr != nil {
			t.Errorf("F_GETFL: %v", ferr)
			return
		}
		if _, ferr := unix.FcntlInt(uintptr(fd), unix.F_SETFL, fl|unix.O_NONBLOCK); ferr != nil {
			t.Errorf("F_SETFL O_NONBLOCK: %v", ferr)
			return
		}
	})
	var eagainSeen bool
	if pty.gate != nil && pty.gate.slot != nil {
		select {
		case pty.gate.slot.ch <- struct{}{}:
			eagainSeen = true
		default:
		}
	}
	if !eagainSeen {
		t.Fatal("could not trigger spurious wakeup on read gate")
	}
	time.Sleep(100 * time.Millisecond)
	select {
	case <-pty.vtDone:
		t.Fatal("read loop exited after EAGAIN")
	default:
	}
	if _, err := pty.Write([]byte("second\n")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "output after EAGAIN", 5*time.Second, func() bool {
		return strings.Contains(strings.Join(pty.tailText(5), " "), "got:second")
	})
}
