//go:build unix

package progresume

import (
	"io"
	"os"
	"syscall"
)

func openTTY() (io.Writer, error) {
	return os.OpenFile("/dev/tty", os.O_WRONLY|syscall.O_NOCTTY, 0)
}
