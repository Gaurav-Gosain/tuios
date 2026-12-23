package session

import "net"

// DialHostPort opens a connection to a TCP port on host's loopback. It goes
// through this machine's daemon and the link to host, and port-connect there
// makes the TCP connection. The returned connection carries raw bytes, and
// its CloseWrite passes a half-close on to the far TCP connection.
func DialHostPort(host, clientVersion string, port int) (net.Conn, error) {
	c, _, err := dialVerbClientThroughHost(host, clientVersion, map[string]any{"host": host, "half_close": true})
	if err != nil {
		return nil, err
	}
	return c.ConnectPort(port)
}
