package daemonclient

import (
	"context"
	"net"
)

// Transport reaches the tuios daemon on one machine. Each Open is a new
// connection to that daemon, on which the caller says hello and speaks the
// verb protocol, the protocol the tuios command line speaks to its own
// daemon.
//
// The implementations today are this machine's socket, a linked machine
// through this machine's daemon, and the tuios host link over SSH that a
// phone opens itself (internal/dial). tuios:// (TRP) is the next one: a TRP
// session opens one stream per Open, so the views above do not change.
type Transport interface {
	// Open returns a new connection to the daemon. The connection keeps the
	// deadlines a verb client sets on it.
	Open(ctx context.Context, opts OpenOptions) (net.Conn, error)
	// Status says how the transport is, for the screen.
	Status() TransportStatus
	// Caps says what the transport's connections can do.
	Caps() Caps
	// Close ends the transport and every connection it opened.
	Close() error
}

// OpenOptions are the facts about one connection that the transport tells
// the far side as it opens it.
type OpenOptions struct {
	// Human marks the connection as the person's: the daemon gives it a
	// presence (attach-presence), which answers prompts for the person.
	// A transport without CapHuman refuses it.
	Human bool
	// Bulk marks a connection that carries file bytes. On a host link it
	// waits behind every other connection, so that a copy does not slow the
	// panes.
	Bulk bool
}

// Caps is a set of transport capabilities.
type Caps uint32

// The capabilities a transport reports.
const (
	// CapHuman says Open takes OpenOptions.Human.
	CapHuman Caps = 1 << iota
	// CapRemote says the daemon is on another machine, so a pane's bytes
	// cross a network and the caller should lease small sizes and keep
	// redraws few.
	CapRemote
	// CapResume says a connection survives a change of network without a
	// new Open, as a TRP session does.
	CapResume
)

// Has reports whether c holds every capability in want.
func (c Caps) Has(want Caps) bool { return c&want == want }

// TransportState is where a transport is in its life.
type TransportState string

// The states of a transport.
const (
	TransportConnecting TransportState = "connecting"
	TransportUp         TransportState = "up"
	TransportDown       TransportState = "down"
	TransportClosed     TransportState = "closed"
)

// TransportStatus is one transport's state for the screen.
type TransportStatus struct {
	// Name says what the transport reaches, such as "this computer" or a
	// host's address.
	Name  string
	State TransportState
	// Text is one short line about the state, such as "Connected, tuios
	// v0.14.0, 12 ms" or why the last attempt failed.
	Text string
	// Detail is what the last failed attempt said in full, as SSH put it,
	// or empty.
	Detail string
	// DaemonVersion and RTTMillis are known while the transport is up and
	// zero otherwise.
	DaemonVersion string
	RTTMillis     int
}
