package config

import (
	"os"
	"path/filepath"
)

// Lock the directory on Unix and a sibling file on Windows. Atomic replacement changes the
// config's inode, so a lock on the file itself would protect only one edit.
func lockConfig(path string) (func(), error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	return holdConfig(path)
}
