//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/stopevent"
	"golang.org/x/sys/windows"
)

func daemonSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}
}

func forceKillCommand(pid int) string { return fmt.Sprintf("taskkill /F /PID %d", pid) }

func stopDaemon(pid int, socketPath string, proved func() bool) error {
	ended := session.WatchProcess(pid)
	err := stopevent.Request(socketPath)
	if err == nil {
		fmt.Printf("Asked the daemon (PID %d) to stop\n", pid)
		return awaitDaemonShutdown(pid, socketPath, ended)
	}
	if !errors.Is(err, stopevent.ErrNotWaiting) {
		return &diagnosticError{
			What:  fmt.Sprintf("Could not ask the tuios daemon (PID %d) to stop: %v.", pid, err),
			Cause: "the daemon runs as another user, or Windows refused access to its stop event.",
			Fix:   fmt.Sprintf("stop it with '%s'. This loses any session state that was not yet written.", forceKillCommand(pid)),
			Err:   err,
		}
	}
	if proved != nil && !proved() {
		return errfmt.Errorf("the daemon (PID %d) ended before tuios could stop it. Nothing was stopped. Run 'tuios kill-server' again", pid)
	}
	if err := terminateDaemon(pid); err != nil {
		return err
	}
	for _, f := range session.DaemonFiles(socketPath) {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "Warning: could not remove %s: %v\n", f, err)
		}
	}
	fmt.Printf("tuios daemon (PID %d) stopped. It did not answer the stop request, so tuios terminated it. Sessions that were not saved are lost.\n", pid)
	return nil
}

func killDaemonProcess(pid int, proved func() bool) error {
	if !proved() {
		return errfmt.Errorf("the daemon (PID %d) ended before tuios could stop it", pid)
	}
	return stopevent.Request(session.DiagnoseDaemon().SocketPath)
}

func terminateDaemon(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid)) //nolint:gosec // a process id fits
	if err != nil {
		return errfmt.Errorf("failed to find daemon process: %w", err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := windows.TerminateProcess(h, 1); err != nil {
		return errfmt.Errorf("failed to stop daemon: %w", err)
	}
	if ev, err := windows.WaitForSingleObject(h, uint32((5 * time.Second).Milliseconds())); err != nil || ev != windows.WAIT_OBJECT_0 {
		return errfmt.Errorf("the daemon (PID %d) did not end after it was terminated", pid)
	}
	return nil
}
