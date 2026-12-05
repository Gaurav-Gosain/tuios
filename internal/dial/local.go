package dial

import (
	"bufio"
	"context"
	"net"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// Local is this machine's daemon, on its socket. SocketPath finds the socket
// (session.GetSocketPath in the tuios binaries), so this package does not
// link the daemon.
type Local struct {
	SocketPath func() (string, error)
}

// Open dials the daemon's socket. The daemon decides from the caller's
// process whether the connection is the person's, so opts.Human asks for
// nothing more.
func (l Local) Open(ctx context.Context, _ daemonclient.OpenOptions) (net.Conn, error) {
	path, err := l.SocketPath()
	if err != nil {
		return nil, errfmt.Errorf("failed to get socket path: %w", err)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, errfmt.Errorf("failed to connect to daemon: %w", err)
	}
	return conn, nil
}

// Status says the transport is up: a socket has no state between dials.
func (l Local) Status() daemonclient.TransportStatus {
	return daemonclient.TransportStatus{Name: "this computer", State: daemonclient.TransportUp, Text: "This computer"}
}

// Caps of a local socket: the person's connections.
func (l Local) Caps() daemonclient.Caps { return daemonclient.CapHuman }

// Close does nothing: each connection closes on its own.
func (l Local) Close() error { return nil }

// ThroughHost is the daemon on a linked machine, reached through this
// machine's daemon and its link (open-host-connection).
type ThroughHost struct {
	Host       string
	SocketPath func() (string, error)
}

// Open dials this machine's daemon and asks it for a connection to Host.
func (h ThroughHost) Open(ctx context.Context, opts daemonclient.OpenOptions) (net.Conn, error) {
	conn, err := Local{SocketPath: h.SocketPath}.Open(ctx, opts)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	br := bufio.NewReader(conn)
	if _, err := daemonclient.OpenHostConnection(conn, br, h.Host, map[string]any{"host": h.Host}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if br.Buffered() == 0 {
		return conn, nil
	}
	return &readAheadConn{Conn: conn, r: br}, nil
}

// Status names the host. The link's own state is the local daemon's
// (list-hosts).
func (h ThroughHost) Status() daemonclient.TransportStatus {
	return daemonclient.TransportStatus{Name: h.Host, State: daemonclient.TransportUp, Text: h.Host}
}

// Caps of a linked machine: the person's connections, over a network.
func (h ThroughHost) Caps() daemonclient.Caps {
	return daemonclient.CapHuman | daemonclient.CapRemote
}

// Close does nothing: each connection closes on its own.
func (h ThroughHost) Close() error { return nil }

type readAheadConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *readAheadConn) Read(p []byte) (int, error) { return c.r.Read(p) }
