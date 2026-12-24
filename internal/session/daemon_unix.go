//go:build !windows && !js

package session

import (
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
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

// GetDaemonPID returns the PID of the running daemon, or 0 when this process
// cannot tell. The process that is proved to hold the start lock comes first.
// After it, on Linux, the socket gives the id, because the number in the pid
// file is the id in the pid namespace of the daemon and can name another
// process here. The socket names the process that first listened on it, which
// ended when a live upgrade went back to the previous binary.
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

	socketPath := strings.TrimSuffix(pidPath, ".pid")
	if proved := LiveDaemonPID(socketPath); proved > 0 {
		return proved
	}
	if peer, ok := daemonSocketPID(); ok {
		return peer
	}
	if _, _, recorded := daemonsock.StartOwner(socketPath); recorded {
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

func daemonSocketPID() (int, bool) {
	if runtime.GOOS != "linux" {
		return 0, false
	}
	socketPath, err := GetSocketPath()
	if err != nil {
		return 0, false
	}
	conn, err := daemonsock.Dial(socketPath)
	if err != nil {
		return 0, false
	}
	defer func() { _ = conn.Close() }()
	return procinfo.PeerPID(conn), true
}
