//go:build unix && !linux

package session

func askpassWatch(pid int, stop <-chan struct{}) <-chan struct{} {
	gone := make(chan struct{})
	if pid > 0 {
		go pollExit(pid, stop, gone)
	}
	return gone
}
