//go:build !windows && !js

package session

import (
	"os"
	"os/signal"
	"strconv"
	"syscall"
)

func (d *Daemon) catchSignals() {
	d.sigCh = make(chan os.Signal, 1)
	signal.Notify(d.sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
}

func (d *Daemon) handleSignals() {
	if d.sigCh == nil {
		d.catchSignals()
	}
	for {
		select {
		case sig := <-d.sigCh:
			switch sig {
			case syscall.SIGINT, syscall.SIGTERM:
				LogBasic("Received %s, shutting down...", sig)
				d.cancel()
				return
			case syscall.SIGHUP:
				LogBasic("Received SIGHUP, ignoring it: config changes are picked up from the file watcher")
			}
		case <-d.ctx.Done():
			return
		}
	}
}

// GetDaemonPID returns the PID of the running daemon.
func GetDaemonPID() int {
	pidPath, err := GetPidFilePath()
	if err != nil {
		return 0
	}

	data, err := os.ReadFile(pidPath)
	if err != nil {
		return 0
	}

	pid, err := strconv.Atoi(string(data))
	if err != nil {
		return 0
	}

	process, err := os.FindProcess(pid)
	if err != nil {
		return 0
	}

	if err := process.Signal(syscall.Signal(0)); err != nil {
		return 0
	}

	return pid
}
