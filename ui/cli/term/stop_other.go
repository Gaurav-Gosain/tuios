//go:build !js && !wasip1

package term

import (
	"os"
	"os/signal"
	"syscall"
)

func stops() (<-chan os.Signal, func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGTERM, syscall.SIGHUP)
	return c, func() { signal.Stop(c) }
}
