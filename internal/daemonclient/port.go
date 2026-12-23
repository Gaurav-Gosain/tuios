package daemonclient

import (
	"bufio"
	"context"
	"net"
	"time"
)

// ConnectPort asks the daemon for a TCP port on its machine's loopback
// (port-connect) and turns the client's connection into that connection. The
// client takes no more calls. CloseWrite of the returned connection passes a
// half-close on. A refusal is the daemon's error, and the client is closed.
func (c *VerbClient) ConnectPort(port int) (net.Conn, error) {
	if _, err := c.Call("port-connect", map[string]int{"port": port}); err != nil {
		_ = c.Close()
		return nil, err
	}
	conn, r := c.Detach()
	_ = conn.SetDeadline(time.Time{})
	return &rawConn{Conn: conn, r: r}, nil
}

type rawConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *rawConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *rawConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Conn.Close()
}

// DialPort opens a connection to a TCP port on the loopback of the Remote's
// machine, on a stream of its own.
func (r *Remote) DialPort(ctx context.Context, port int) (net.Conn, error) {
	conn, err := r.t.Open(ctx, OpenOptions{})
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	vc, err := NewConn(conn, r.version)
	if err != nil {
		return nil, err
	}
	raw, err := vc.ConnectPort(port)
	if err == nil && ctx.Err() != nil {
		_ = raw.Close()
		return nil, ctx.Err()
	}
	return raw, err
}
