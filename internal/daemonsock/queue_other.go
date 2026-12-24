//go:build !darwin

package daemonsock

func queueMayBeFull(string) bool { return false }
