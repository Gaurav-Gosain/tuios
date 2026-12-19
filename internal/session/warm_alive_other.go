//go:build !linux

package session

func processAlive(int) bool { return true }
