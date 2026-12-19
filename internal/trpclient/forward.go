package trpclient

import (
	"context"
	"time"

	"tuios.dev/trp/session"
)

// Forward opens a connection to TCP port on the loopback of the server. It
// returns once the server has reached the port.
func (c *Client) Forward(ctx context.Context, port uint16) (*session.ForwardConn, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, _, err := c.waitUp(ctx)
	if err != nil {
		return nil, err
	}
	return session.OpenForward(ctx, conn, c.nextID.Add(1), port, session.NewPacer(conn.RTTStats))
}
