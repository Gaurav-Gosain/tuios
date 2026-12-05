package session

import (
	"bufio"
	"net"
	"time"
)

// DialHostPort opens a connection to a TCP port on host's loopback. It goes
// through this machine's daemon and the link to host, and port-connect there
// makes the TCP connection. The returned connection carries raw bytes, and
// its CloseWrite passes a half-close on to the far TCP connection.
func DialHostPort(host, clientVersion string, port int) (net.Conn, error) {
	c, _, err := dialVerbClientThroughHost(host, clientVersion, map[string]any{"host": host, "half_close": true})
	if err != nil {
		return nil, err
	}
	if _, err := c.Call("port-connect", map[string]int{"port": port}); err != nil {
		_ = c.Close()
		return nil, err
	}
	conn, r := c.Detach()
	_ = conn.SetDeadline(time.Time{})
	return &bufferedConn{Conn: conn, r: r}, nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func (b *bufferedConn) CloseWrite() error {
	if cw, ok := b.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return b.Conn.Close()
}
