package app

import (
	"errors"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
)

func trashAvailable() bool { return filetrash.Available() }

func trashPaths(paths []string, now time.Time) (int, error) { return filetrash.Put(paths, now) }

func trashPathsUndoable(paths []string, now time.Time) ([]filetrash.Item, error) {
	return filetrash.PutUndoable(paths, now)
}

func trashError(err error) string {
	if errors.Is(err, syscall.EXDEV) {
		return "That file is on another disk. tuios can not trash it. Use permanent delete."
	}
	if errors.Is(err, filetrash.ErrNoTrash) || err != nil && strings.Contains(err.Error(), "no trash on this system") {
		return "This system has no trash. Use permanent delete."
	}
	return fileOpError(err)
}
