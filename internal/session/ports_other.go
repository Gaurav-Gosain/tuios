//go:build !linux && !darwin

package session

const portsSupported = false

func paneTrees(roots map[int]paneProc) map[int]paneProc { return roots }

func listeningSockets(map[int]paneProc) []listenHit { return nil }

func listenAddrs(int) []string { return nil }

func listenFingerprint() (uint64, bool) { return 0, false }
