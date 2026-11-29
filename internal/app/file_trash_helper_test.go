package app

import (
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
)

// tempTrash points the trash at a folder made for this test.
func tempTrash(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Trash")
	prev := filetrash.DirFunc
	filetrash.DirFunc = func() (string, error) { return dir, nil }
	t.Cleanup(func() { filetrash.DirFunc = prev })
	return dir
}
