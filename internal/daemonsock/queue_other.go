//go:build !darwin

package daemonsock

func queueMayBeFull(string, bool) bool { return false }
