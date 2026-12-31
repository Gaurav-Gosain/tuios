//go:build darwin || linux

package config

import (
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigPipeDoesNotWaitForWriter(t *testing.T) {
	for _, include := range []bool{false, true} {
		dir := t.TempDir()
		pipe := filepath.Join(dir, "pipe.toml")
		if err := unix.Mkfifo(pipe, 0600); err != nil {
			t.Fatal(err)
		}
		path := pipe
		if include {
			path = filepath.Join(dir, "config.toml")
			if err := os.WriteFile(path, []byte("include = [\"pipe.toml\"]\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.OpenFile(pipe, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := LoadLayered(path); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Error("accepted a named pipe")
			}
		case <-time.After(time.Second):
			t.Errorf("config read blocked on a named pipe, include %t", include)
		}
		_ = f.Close()
	}
}
