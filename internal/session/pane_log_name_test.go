package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewPaneLogDoesNotReuseAFile(t *testing.T) {
	win := WindowState{CustomName: "build"}
	now := time.Unix(1800000000, 0)
	first := paneLogName("demo", win, now)
	next := paneLogName("demo", win, now.Add(time.Millisecond))
	if first == next {
		t.Errorf("Two starts one millisecond apart give the same name %q.", first)
	}
	path := filepath.Join(t.TempDir(), first)
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openPartMode(fileFS{}, path, true)
	if f != nil {
		_ = f.Close()
	}
	if !errors.Is(err, os.ErrExist) {
		t.Errorf("The new log returned %v. Expected a file conflict.", err)
	}
	f, err = openPart(fileFS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "first" {
		t.Errorf("The original file contains %q. Read error %v.", b, err)
	}
}
