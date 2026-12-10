//go:build !windows && (!linux || android) && !darwin

package fileops

func renameExclusive(src, dst string) (done bool, err error) { return false, nil }
