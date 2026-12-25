package session

import (
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

var (
	inProcessDaemon     *Daemon
	inProcessDaemonOnce sync.Once
	inProcessDaemonErr  error
)

// EnsureDaemonRunningWith ensures the TUIOS daemon is running. If it is not,
// it starts the daemon in-process in a background goroutine, and returns nil
// once the daemon is ready or an error if it fails to start.
//
// version is the build of whoever is starting it, which the daemon reports back
// to every client that connects so the two can tell whether they are the same
// build. Empty is allowed and means the caller does not know.
//
// The caller passes the user's [daemon] settings. This package deliberately does not read the
// config file (it would invert the layering, and the daemon outlives every
// process that could own one), so the settings arrive from whoever starts it:
// `tuios daemon` fills them in runDaemon, and a server does it here.
//
// Without this, a daemon autostarted by tuios-web ran with the built-in
// defaults while the same daemon autostarted by `tuios attach` honoured the
// file, so whether agent detection was on came down to which command happened
// to win the start race.
//
// cfg is used only when this call is the one that starts the daemon. An
// already-running daemon keeps the settings it started with, since they are
// its own and it outlives this process.
func EnsureDaemonRunningWith(version string, cfg *DaemonConfig) error {
	if running, err := DaemonAvailable(); err != nil || running {
		return err
	}

	inProcessDaemonOnce.Do(func() {
		if cfg == nil {
			cfg = &DaemonConfig{}
		}
		cfg.Version = version
		if cfg.Version == "" {
			cfg.Version = "in-process"
		}
		inProcessDaemon = NewDaemon(cfg)

		if err := inProcessDaemon.Start(); err != nil {
			inProcessDaemonErr = errfmt.Errorf("failed to start in-process daemon: %w", err)
			return
		}
	})

	if inProcessDaemonErr != nil {
		return inProcessDaemonErr
	}

	const timeout = 5 * time.Second
	if running, err := WaitForDaemon(timeout); running || err != nil {
		return err
	}
	return errfmt.Errorf("daemon did not start within %v", timeout)
}

// WaitForDaemon retries absent and inconclusive probes until the deadline.
func WaitForDaemon(timeout time.Duration) (bool, error) {
	path, err := GetSocketPath()
	if err != nil {
		return false, err
	}
	deadline := time.Now().Add(timeout)
	wait := time.Millisecond
	for time.Now().Before(deadline) {
		step := time.Now().Add(min(wait, time.Until(deadline)))
		var running bool
		running, err = DaemonAvailableAt(path, time.Until(step))
		if running {
			return true, nil
		}
		time.Sleep(time.Until(step))
		wait = min(wait*2, 50*time.Millisecond)
	}
	return false, err
}

// StopInProcessDaemon stops the in-process daemon if it was started.
// This should be called during graceful shutdown.
func StopInProcessDaemon() {
	if inProcessDaemon != nil {
		inProcessDaemon.Stop()
	}
}
