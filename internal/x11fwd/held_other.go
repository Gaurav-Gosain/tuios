//go:build !unix

package x11fwd

import (
	"errors"
	"net"
)

var errNoHeld = errors.New("this system cannot hand an X display to another process")

// Held is a display number that a long-lived process keeps bound while no
// link serves it. This system cannot pass listeners between processes.
type Held struct{}

// Reserve fails on this system.
func Reserve() (*Held, error) { return nil, errNoHeld }

// Number is the display number.
func (h *Held) Number() int { return 0 }

// Refuse does nothing on this system.
func (h *Held) Refuse() {}

// Send fails on this system.
func (h *Held) Send(*net.UnixConn) error { return errNoHeld }

// Close does nothing on this system.
func (h *Held) Close() {}

// Receive fails on this system.
func Receive(*net.UnixConn) ([]net.Listener, error) { return nil, errNoHeld }
