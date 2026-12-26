package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const daemonStartTimeout = 5 * time.Second

const daemonStartLimit = 60 * time.Second

var errDaemonUnreachable = errors.New("no daemon is running and one could not be started")

func ensureDaemon() error { return ensureDaemonWithNotice(true) }

func ensureDaemonWithNotice(announce bool) error {
	if err := session.CheckSocketEnv(); err != nil {
		return err
	}
	if running, err := session.DaemonAvailable(); err != nil || running {
		return err
	}

	if announce {
		n, _ := fmt.Println("Starting tuios daemon...")
		testknob.Wrote(n + 1)
	}
	if err := spawnDaemon(); err != nil {
		return &diagnosticError{
			What:  fmt.Sprintf("The tuios daemon could not be started: %v.", err),
			Cause: "the tuios binary could not be re-executed, or the socket directory is not writable.",
			Fix:   "run 'tuios daemon' in another terminal to see why it fails to start.",
			Err:   errfmt.Errorf("%w: %w", errDaemonUnreachable, err),
		}
	}
	return nil
}

func daemonStderr() *os.File {
	path := session.DefaultDaemonLogPath()
	if dir := filepath.Dir(path); dir != "" {
		_ = os.MkdirAll(dir, 0o700)
	}
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil
	}
	return fh
}

var spawnDaemon = func() error { return startDaemonBackground() }

func startDaemonBackground(daemonArgs ...string) error {
	if len(daemonArgs) == 0 {
		if running, err := startDaemonThroughService(); err != nil || running {
			return err
		}
	}

	if handled, err := startDaemonThroughApp(daemonArgs); handled {
		return err
	}

	executable, err := os.Executable()
	if err != nil {
		return errfmt.Errorf("failed to get executable path: %w", err)
	}

	cmd := exec.Command(executable, append([]string{"daemon"}, daemonArgs...)...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = daemonStderr()
	cmd.SysProcAttr = daemonSysProcAttr()

	if err := cmd.Start(); err != nil {
		return errfmt.Errorf("failed to start daemon: %w", err)
	}

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	path, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	changed := make(chan struct{}, 1)
	if w, err := dirwatch.Watch(filepath.Dir(path), func() { dirwatch.Nudge(changed) }); err == nil {
		defer w.Close()
	}
	return waitForDaemonStart(exited, changed, func(timeout time.Duration) (bool, error) {
		return session.DaemonAvailableAt(path, timeout)
	})
}

func waitForDaemonStart(exited <-chan error, changed <-chan struct{}, probe func(time.Duration) (bool, error)) error {
	start := time.Now()
	deadline := start.Add(daemonStartLimit)
	noted := false
	childGone := false
	var childErr error
	var probeErr error
	wait := time.Millisecond
	for time.Now().Before(deadline) {
		step := time.Now().Add(min(wait, time.Until(deadline)))
		var running bool
		running, probeErr = probe(time.Until(step))
		if running {
			return nil
		}
		if !noted && !childGone && time.Since(start) >= daemonStartTimeout {
			noted = true
			fmt.Fprintln(os.Stderr, "The daemon is slow to start. tuios waits while it runs.")
		}
		select {
		case childErr = <-exited:
			childGone = true
			exited = nil
			if grace := time.Now().Add(time.Second); grace.Before(deadline) {
				deadline = grace
			}
		case <-changed:
		case <-time.After(time.Until(step)):
		}
		wait = min(wait*2, 50*time.Millisecond)
	}

	if probeErr != nil {
		return probeErr
	}
	if childGone {
		if childErr != nil {
			return errfmt.Errorf("the daemon exited immediately: %w", childErr)
		}
		return errors.New("the daemon exited immediately without taking the socket")
	}
	return errfmt.Errorf("daemon did not start within %v", daemonStartLimit)
}
