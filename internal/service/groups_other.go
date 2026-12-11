//go:build !linux

package service

// GroupsMissing returns nil: only a systemd user manager keeps old groups.
func GroupsMissing() []string { return nil }
