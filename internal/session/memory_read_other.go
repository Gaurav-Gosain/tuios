//go:build !linux

package session

func readMemory() (memoryRead, bool) { return memoryRead{}, false }

func readOOMKills() (uint64, bool) { return 0, false }
