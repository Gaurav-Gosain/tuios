//go:build !linux

package session

func holdsFileLock(int, string) bool { return false }
