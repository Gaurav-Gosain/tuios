//go:build unix

package terminal

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"tuios.dev/vt"
)

func handSignalAfterResize(t *testing.T, shellPgid func(child int) int) bool {
	t.Helper()
	exit := make(chan string, 4)
	data := make(chan struct{}, 64)
	owner, err := NewWindowInCell("", "signal-test", "signal", 0, 0, 42, 12, 0, exit, data, 100, 9, 19, "/bin/sh", "-c", "sleep 30")
	if err != nil {
		t.Fatalf("NewWindowInCell: %v", err)
	}
	t.Cleanup(func() { owner.Close() })
	if owner.ShellPgid <= 0 {
		t.Skip("the child's process group is not known")
	}
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	w := &Window{
		Tiled:     true,
		Width:     42,
		Height:    12,
		Terminal:  vt.NewEmulator(40, 10),
		Pty:       owner.Pty,
		Cmd:       &exec.Cmd{Process: self},
		ShellPgid: shellPgid(owner.ShellPgid),
	}
	winch := make(chan os.Signal, 4)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)

	w.Resize(80, 30)

	select {
	case <-winch:
		return true
	case <-time.After(300 * time.Millisecond):
		return false
	}
}

// TestResizeAtThePromptSignalsTheShellOnce: while the shell holds the
// foreground, the kernel's SIGWINCH for the winsize write is the shell's, and
// a second one sent by hand is a second WINCH trap and prompt redraw whenever
// the shell runs its handler between the two. Measured for this change: 20
// swaps printed 24 trap lines in one of four runs in a standalone bash pane,
// and 20 for 20 in a daemon pane. Issue 151 saw six swaps print eight lines.
//
// The window shares a real pty with a child that holds its foreground, and the
// window's Cmd is this test process: a SIGWINCH sent by hand lands here, and
// the kernel's SIGWINCH for the winsize write goes to the child.
//
// Negative control: with tellGuest calling TriggerRedraw unconditionally, as
// before, the hand signal arrives and this fails every time.
func TestResizeAtThePromptSignalsTheShellOnce(t *testing.T) {
	if handSignalAfterResize(t, func(child int) int { return child }) {
		t.Fatal("ASSERTION: a resize sent the shell a SIGWINCH by hand while the shell held the foreground, " +
			"where the kernel had already signalled it")
	}
}

// TestResizeDuringAJobStillSignalsTheShell: while a job holds the foreground,
// the kernel signals the job, and the shell learns the new size only from the
// SIGWINCH sent by hand. fish reads a stale $COLUMNS in the rest of the
// command line without it.
func TestResizeDuringAJobStillSignalsTheShell(t *testing.T) {
	if !handSignalAfterResize(t, func(int) int { return syscall.Getpgrp() }) {
		t.Fatal("ASSERTION: a resize during a job sent the shell no SIGWINCH by hand, " +
			"so the shell is never told the size")
	}
}
