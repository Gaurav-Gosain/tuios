//go:build windows

package session

import (
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/stopevent"
	"golang.org/x/sys/windows"
)

func (d *Daemon) catchSignals() {}

func (d *Daemon) handleSignals() {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	stopCh, err := stopevent.Watch(d.manager.SocketPath(), d.ctx.Done())
	if err != nil {
		logPrintf("Warning: the stop event could not be made: %v. tuios kill-server will terminate this daemon, and sessions are not saved.", err)
	}

	select {
	case sig := <-sigCh:
		LogBasic("Received %s, shutting down...", sig)
		d.cancel()
	case <-stopCh:
		LogBasic("kill-server asked the daemon to stop, shutting down...")
		d.cancel()
	case <-d.ctx.Done():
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

	socketPath := strings.TrimSuffix(pidPath, ".pid")
	if proved := LiveDaemonPID(socketPath); proved > 0 {
		return proved
	}
	if _, _, recorded := daemonsock.StartOwner(socketPath); recorded {
		return 0
	}

	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0
	}
	windows.CloseHandle(handle)

	return pid
}
