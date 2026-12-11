//go:build !unix

package session

func peerGroupOf(int) (int, bool) { return 0, false }
