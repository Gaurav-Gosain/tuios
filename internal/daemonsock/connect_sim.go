//go:build sim

package daemonsock

import (
	"net"
	"time"
)

// Memory answers a dial in place of the socket at path. A test world sets it
// before it starts a client.
var Memory func(path string) (net.Conn, error)

func connect(path string, timeout time.Duration) (net.Conn, error) {
	if Memory != nil {
		return Memory(path)
	}
	return net.DialTimeout("unix", path, timeout)
}
