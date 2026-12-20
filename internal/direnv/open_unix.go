//go:build unix

package direnv

import (
	"os"
	"syscall"
)

func openNoFollow(path string) (*os.File, error) {
	// #nosec G304 - the caller reads a .tuios-env file on purpose.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
