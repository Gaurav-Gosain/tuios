//go:build !linux

package session

func containerMemory() int64 { return 0 }

func readOOMKills() (uint64, bool) { return 0, false }
