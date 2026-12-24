//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func daemonSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func stopDaemon(pid int, socketPath string, proved func() bool) error {
	ended := session.WatchProcess(pid)
	if err := killDaemonProcess(pid, proved); err != nil {
		return err
	}
	return awaitDaemonShutdown(pid, socketPath, ended)
}

func forceKillCommand(pid int) string { return fmt.Sprintf("kill -9 %d", pid) }

func killDaemonProcess(pid int, proved func() bool) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return errfmt.Errorf("failed to find daemon process: %w", err)
	}

	if proved != nil && !proved() {
		return errfmt.Errorf("the daemon (PID %d) ended before tuios could stop it. Nothing was stopped. Run 'tuios kill-server' again", pid)
	}

	if err := process.Signal(syscall.SIGTERM); err != nil {
		return errfmt.Errorf("failed to stop daemon: %w", err)
	}

	if proved != nil && proved() {
		_ = process.Signal(syscall.SIGCONT)
	}
	fmt.Printf("Sent SIGTERM to daemon (PID %d)\n", pid)
	return nil
}
