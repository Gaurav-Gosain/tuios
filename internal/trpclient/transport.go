package trpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var _ daemonclient.Transport = (*Client)(nil)

// Open opens a daemon stream: a new connection to the daemon's socket on the
// server, carried byte for byte. It speaks the verb protocol, and the verbs
// that hold the connection, such as stream-pane, work on it as on the local
// socket. The daemon takes the connections of its TRP server as the
// person's, so opts.Human asks for nothing more. A daemon stream ends with
// the TRP connection it is on: after a loss the caller opens a new one.
func (c *Client) Open(ctx context.Context, _ daemonclient.OpenOptions) (net.Conn, error) {
	conn, _, err := c.waitUp(ctx)
	if err != nil {
		return nil, err
	}
	st, err := session.OpenStream(ctx, conn, session.StreamOpen{Family: uint32(frame.FamilyDaemon)}, nil)
	if err != nil {
		return nil, err
	}
	return &streamConn{Stream: st, conn: conn}, nil
}

// Status says how the TRP connection is, for the screen.
func (c *Client) Status() daemonclient.TransportStatus {
	c.mu.Lock()
	conn, up, err := c.conn, c.up, c.err
	c.mu.Unlock()
	st := daemonclient.TransportStatus{Name: "tuios://" + c.name, State: daemonclient.TransportConnecting, Text: "Connecting"}
	switch {
	case errors.Is(err, ErrClosed):
		st.State, st.Text = daemonclient.TransportClosed, "Closed"
	case err != nil:
		st.State, st.Text, st.Detail = daemonclient.TransportDown, "Disconnected", err.Error()
	default:
		select {
		case <-up:
			rtt := int(conn.RTTStats().Smoothed / time.Millisecond)
			st.State, st.RTTMillis = daemonclient.TransportUp, rtt
			st.Text = fmt.Sprintf("Connected over %s%s, %d ms", conn.Kind(), c.pathText(conn), rtt)
		default:
		}
	}
	return st
}

// Caps of a TRP connection: the person's connections, over a network.
func (c *Client) Caps() daemonclient.Caps {
	return daemonclient.CapHuman | daemonclient.CapRemote
}

type streamConn struct {
	transport.Stream
	conn transport.Conn
}

func (s *streamConn) LocalAddr() net.Addr  { return s.conn.LocalAddr() }
func (s *streamConn) RemoteAddr() net.Addr { return s.conn.RemoteAddr() }

func (s *streamConn) SetDeadline(t time.Time) error {
	return errors.Join(s.SetReadDeadline(t), s.SetWriteDeadline(t))
}
