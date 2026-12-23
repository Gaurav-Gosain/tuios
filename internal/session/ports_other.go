//go:build !linux && !darwin

package session

import "net/netip"

const portsSupported = false

func paneTrees(roots map[int]paneProc) map[int]paneProc { return roots }

func listeningSockets(map[int]paneProc) []listenHit { return nil }

func peerOf(server, client netip.AddrPort) (peerSocket, peerState) {
	return peerSocket{server: server, client: client}, peerGone
}

func holdsSocket(int, peerSocket) bool { return false }

func listenFingerprint() (uint64, bool) { return 0, false }
