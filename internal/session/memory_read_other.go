//go:build !linux

package session

func readOOMKills() (uint64, bool) { return 0, false }
