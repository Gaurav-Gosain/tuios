package session

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

func syncSaved(path string) error {
	err := atomicfile.Sync(path)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	return syncLocked(path)
}

func syncLocked(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	if !info.Mode().IsRegular() || perm&0o400 != 0 {
		return atomicfile.Sync(path)
	}
	f, err := openLocked(path, perm)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return atomicfile.SyncOpened(f)
}

func openLocked(path string, perm fs.FileMode) (*os.File, error) {
	unlockSavedMu.Lock()
	defer unlockSavedMu.Unlock()
	release, err := holdSavedDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer release()
	if err := os.Chmod(path, 0o400); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.Join(err, os.Chmod(path, perm))
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
