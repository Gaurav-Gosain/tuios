//go:build !sim

package daemonsock

import (
	"net"
	"time"
)

func connect(path string, timeout time.Duration) (net.Conn, error) {
	return net.DialTimeout("unix", path, timeout)
}
