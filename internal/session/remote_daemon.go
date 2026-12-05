package session

import (
	"net"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// RemoteDaemon takes the place of the local socket for the connections this
// process makes to its own daemon. tuios connect sets it to reach the daemon
// of another machine over TRP, so the attach and every verb client of the
// process go there.
type RemoteDaemon struct {
	// Name names the daemon in messages, such as tuios://buildbox.
	Name string
	// Attach opens a connection for the attach protocol.
	Attach func() (net.Conn, error)
	// Verb opens a connection for the JSON verb protocol.
	Verb func() (net.Conn, error)
}

var remoteDaemon atomic.Pointer[RemoteDaemon]

// SetRemoteDaemon makes r the daemon of this process. Nil goes back to the
// local socket.
func SetRemoteDaemon(r *RemoteDaemon) { remoteDaemon.Store(r) }

func (c *TUIClient) connectRemote(r *RemoteDaemon, version string, width, height int, caps *ClientCapabilities) error {
	conn, err := r.Attach()
	if err != nil {
		return err
	}
	c.conn = conn
	c.br = nil
	c.viaHost = r.Name
	c.handshaking = true
	err = c.handshake(version, width, height, caps)
	c.handshaking = false
	if err != nil {
		_ = conn.Close()
		return err
	}
	return nil
}

func dialRemoteVerbClient(r *RemoteDaemon, clientVersion string) (*VerbClient, error) {
	conn, err := r.Verb()
	if err != nil {
		return nil, err
	}
	return daemonclient.NewConn(conn, clientVersion)
}
