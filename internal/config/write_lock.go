package config

import (
	"os"
	"path/filepath"
)

func lockConfig(path string) (func(), error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	return holdConfig(path)
}
