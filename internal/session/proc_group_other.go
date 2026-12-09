//go:build !unix

package session

func procGroupOf(int) (pgid, sid int, ok bool) { return 0, 0, false }
