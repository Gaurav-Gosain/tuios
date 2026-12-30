// Package agents is the Iris Agents view of guios2: the grouped fleet list,
// live conversations, and pending questions across this machine and every
// linked machine via internal/appui and internal/federation.
package agents

import (
	"bufio"
	"context"
	"net"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type localTransport struct {
	name   string
	socket string
}

// LocalTransport returns a daemonclient.Transport connected to a local tuios
// daemon socket.
func LocalTransport(name, socketPath string) dc.Transport {
	if name == "" {
		name = "This machine"
	}
	return &localTransport{name: name, socket: socketPath}
}

func (t *localTransport) Open(ctx context.Context, _ dc.OpenOptions) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", t.socket)
}

func (t *localTransport) Status() dc.TransportStatus {
	return dc.TransportStatus{Name: t.name, State: dc.TransportUp}
}

func (t *localTransport) Caps() dc.Caps { return dc.CapHuman }

func (t *localTransport) Close() error { return nil }

type hostTransport struct {
	socket string
	host   string
}

// HostTransport returns a daemonclient.Transport that reaches host through the
// local daemon's open-host-connection verb (backed by internal/federation).
func HostTransport(socketPath, host string) dc.Transport {
	return &hostTransport{socket: socketPath, host: host}
}

func (t *hostTransport) Open(ctx context.Context, _ dc.OpenOptions) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", t.socket)
	if err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(conn, 8<<10)
	if _, err := dc.OpenHostConnection(conn, br, t.host, map[string]any{"host": t.host}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &bufferedConn{Conn: conn, br: br}, nil
}

func (t *hostTransport) Status() dc.TransportStatus {
	return dc.TransportStatus{Name: t.host, State: dc.TransportUp}
}

func (t *hostTransport) Caps() dc.Caps { return dc.CapHuman | dc.CapRemote }

func (t *hostTransport) Close() error { return nil }

type bufferedConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.br.Read(p)
}
