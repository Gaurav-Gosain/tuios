//go:build !sim

package config

import "github.com/fsnotify/fsnotify"

func newFileWatcher() (*fsnotify.Watcher, error) { return fsnotify.NewWatcher() }
