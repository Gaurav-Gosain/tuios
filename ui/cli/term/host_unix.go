//go:build !windows && !js && !wasip1

package term

import (
	"os"
	"os/signal"
	"syscall"
)

func resizes() (<-chan os.Signal, func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGWINCH)
	return c, func() { signal.Stop(c) }
}
