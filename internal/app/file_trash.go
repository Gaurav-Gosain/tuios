package app

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
)

func trashAvailable() bool { return filetrash.Available() }

func trashPathsUndoable(paths []string, now time.Time) ([]filetrash.Item, error) {
	return filetrash.PutUndoable(paths, now, nil)
}
