package trpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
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
	st, err := openStream(ctx, conn, session.StreamOpen{Family: uint32(frame.FamilyDaemon)}, nil)
	if err != nil {
		return nil, err
	}
	return &daemonConn{streamConn: streamConn{Stream: st, conn: conn}}, nil
}

// StreamRefusedError reports a daemon stream the server did not take.
type StreamRefusedError struct {
	// Code is the code of the refusal, session.CodeNotAuthorized when the
	// key may not open such a stream.
	Code uint64
	// Message is what the server said.
	Message string
}

func (e *StreamRefusedError) Error() string {
	return "the TRP server refused the stream: " + e.Message
}

// Key reports that the server refused the stream for the key of the client.
// The key of a paired device may open host link streams only (OpenLink).
func (e *StreamRefusedError) Key() bool { return e.Code == session.CodeNotAuthorized }

type daemonConn struct {
	streamConn
	mu      sync.Mutex
	begun   bool
	head    []byte
	refused error
}

func (d *daemonConn) begin() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.begun {
		return d.refused
	}
	one := make([]byte, 1)
	if _, err := io.ReadFull(d.Stream, one); err != nil {
		return err
	}
	d.begun = true
	if frame.Type(one[0]) != frame.TypeError {
		d.head = one
		return nil
	}
	e, err := readAnswer(io.MultiReader(bytes.NewReader(one), d.Stream))
	if err != nil {
		e.Message = "it gave no reason"
	}
	d.refused = &StreamRefusedError{Code: e.Code, Message: e.Message}
	return d.refused
}

func (d *daemonConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := d.begin(); err != nil {
		return 0, err
	}
	d.mu.Lock()
	n := copy(p, d.head)
	d.head = nil
	d.mu.Unlock()
	if n > 0 {
		return n, nil
	}
	return d.Stream.Read(p)
}

func (d *daemonConn) Write(p []byte) (int, error) {
	n, err := d.Stream.Write(p)
	if err != nil {
		_ = d.SetReadDeadline(time.Now().Add(time.Second))
		if refused, ok := errors.AsType[*StreamRefusedError](d.begin()); ok {
			return n, refused
		}
	}
	return n, err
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
