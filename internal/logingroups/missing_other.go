//go:build !linux

package logingroups

// Missing returns nil: tuios checks group membership only on Linux.
func Missing() []string { return nil }

// MissingFrom returns nil: tuios checks group membership only on Linux.
func MissingFrom(int) []string { return nil }
