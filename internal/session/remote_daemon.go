package session

import (
	"net"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// RemoteDaemon takes the place of the local socket for the connections this
// process makes to its own daemon. tuios connect sets it to reach the daemon
// of another machine over TRP, so the attach and every verb client of the
// process go there.
type RemoteDaemon struct {
	VisibleScreens bool
	// Name names the daemon in messages, such as tuios://buildbox.
	Name string
	// Attach opens a connection for the attach protocol.
	Attach func() (net.Conn, error)
	// Verb opens a connection for the JSON verb protocol.
	Verb func() (net.Conn, error)
	// Daemon opens a plain connection to the daemon, like one to its
	// socket. It carries the verbs that hold the connection after their
	// reply, such as open-host-connection.
	Daemon func() (net.Conn, error)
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
	if r.VisibleScreens && c.EarlyAttach != nil && len(c.EarlyScreens) == 0 {
		c.EarlyScreens = []string{VisibleWorkspaceScreens}
		c.EarlyHistory = true
	}
	c.handshaking = true
	err = c.handshake(version, width, height, caps)
	c.handshaking = false
	if err != nil {
		_ = conn.Close()
		return err
	}
	return nil
}

// ReconnectState returns the start of a live transport outage and the signals
// for a change or client shutdown. Ordinary sockets have no transport watch.
func (c *TUIClient) ReconnectState() (since time.Time, changed, done <-chan struct{}) {
	if c == nil || c.viaHost == "" {
		return time.Time{}, nil, nil
	}
	link, ok := c.conn.(interface {
		ReconnectState() (time.Time, <-chan struct{})
	})
	if !ok {
		return time.Time{}, nil, nil
	}
	select {
	case <-c.done:
		return time.Time{}, nil, nil
	default:
	}
	since, changed = link.ReconnectState()
	return since, changed, c.done
}

func dialHub() (net.Conn, error) {
	if r := remoteDaemon.Load(); r != nil {
		if r.Daemon == nil {
			return nil, errfmt.Errorf("%s cannot open a host connection", r.Name)
		}
		conn, err := r.Daemon()
		if err != nil {
			return nil, errfmt.Errorf("failed to connect to %s: %w", r.Name, err)
		}
		return conn, nil
	}
	socketPath, err := GetSocketPath()
	if err != nil {
		return nil, errfmt.Errorf("failed to get socket path: %w", err)
	}
	conn, err := daemonsock.Dial(socketPath)
	if err != nil {
		return nil, errfmt.Errorf("failed to connect to daemon: %w", err)
	}
	return conn, nil
}

func dialRemoteVerbClient(r *RemoteDaemon, clientVersion string) (*VerbClient, error) {
	conn, err := r.Verb()
	if err != nil {
		return nil, err
	}
	c, err := daemonclient.NewConn(conn, clientVersion)
	if err != nil {
		return nil, err
	}
	c.SetRedial(func() (*VerbClient, error) { return dialRemoteVerbClient(r, clientVersion) })
	return c, nil
}
