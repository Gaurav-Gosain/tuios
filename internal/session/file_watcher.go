//go:build !sim

package session

import "github.com/fsnotify/fsnotify"

func newFileWatcher() (*fsnotify.Watcher, error) { return fsnotify.NewWatcher() }
