package main

import (
	"context"
	"net"
)

// Transport reaches the tuios daemon on one computer. Each Open is a new
// connection to that daemon, which speaks the verb protocol, the same
// protocol the tuios command line speaks to its own daemon.
//
// The first transport is the tuios host link over SSH (linkTransport): the
// phone runs "tuios stdio-proxy" on the computer and carries the link's
// frames itself. tuios:// (TRP over QUIC) is the next one, behind the same
// interface, so the views and the notifications do not change with it.
type Transport interface {
	// Open returns a new connection to the daemon. With human set, the
	// connection is the person's: the daemon gives it a presence, which
	// answers prompts for the person.
	Open(ctx context.Context, human bool) (net.Conn, error)
	// Status says in one short line how the transport is, for the screen.
	Status() string
	// Close ends the transport and every connection it opened.
	Close() error
}
