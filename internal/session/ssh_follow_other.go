//go:build !linux && !darwin

package session

func readParentAndOwner(int) (int, int, bool) { return 0, 0, false }

// readsArgvExact is false: there is no exact argument reader here, so no
// client can be found and findRemoteClient does not walk the pane's processes
// only to read nothing from each.
const readsArgvExact = false

func readArgvExact(int) []string { return nil }
