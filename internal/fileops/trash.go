package fileops

import (
	"errors"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
)

// Trash moves paths to the trash and answers how many went.
func Trash(paths []string, now time.Time) (int, error) { return filetrash.Put(paths, now) }

// ExplainTrash says in plain words why a move to the trash failed.
func ExplainTrash(err error) string {
	if errors.Is(err, syscall.EXDEV) {
		return "That file is on another disk. tuios can not trash it. Use permanent delete."
	}
	if errors.Is(err, filetrash.ErrNoTrash) || err != nil && strings.Contains(err.Error(), "no trash on this system") {
		return "This system has no trash. Use permanent delete."
	}
	return Explain(err)
}
