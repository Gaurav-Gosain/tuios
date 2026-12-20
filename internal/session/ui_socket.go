package session

import (
	"path/filepath"
	"runtime"
)

// UISocketPath is the socket a tuios.dev/ui app in the pane serves agents
// on: a file for the pane in a ui folder next to the daemon's socket. It is
// empty on Windows, where the daemon socket is a named pipe.
func UISocketPath(daemonSocket, windowID string) string {
	if runtime.GOOS == "windows" || daemonSocket == "" || windowID == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(daemonSocket), "ui", windowID+".sock")
}
