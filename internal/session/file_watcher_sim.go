//go:build sim

package session

import (
	"errors"

	"github.com/fsnotify/fsnotify"
)

func newFileWatcher() (*fsnotify.Watcher, error) {
	return nil, errors.New("a test world has no file watcher")
}
