package trpclient

import (
	"context"
	"errors"
	"net/url"
	"time"

	"tuios.dev/trp/reach"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

const relayWait = 15 * time.Second

func (c *Client) openPaths() error {
	if c.opts.Node.IsZero() {
		return errors.New("a connection through a relay needs the node id of the server")
	}
	if c.opts.RelayKey == nil {
		return errors.New("a connection through a relay needs a relay key")
	}
	pc, err := reach.New(reach.Config{Key: c.opts.RelayKey, Relays: c.opts.Relays, Build: c.opts.Build, Logf: c.opts.Logf})
	if err != nil {
		return err
	}
	if len(c.opts.Ticket) > 0 {
		if err := pc.AddTicket(c.opts.Ticket); err != nil {
			c.opts.Logf("trp: the kept relay ticket is not valid: %v", err)
		}
	}
	c.paths, c.pt = pc, transport.NewPacketTransport(pc)
	return nil
}

func (c *Client) closePaths() {
	if c.pt != nil {
		_ = c.pt.Close()
	}
	if c.paths != nil {
		_ = c.paths.Close()
	}
}

type dialed struct {
	conn transport.Conn
	err  error
}

func (c *Client) dial(ctx context.Context) (transport.Conn, error) {
	if c.paths == nil {
		return c.dialer.Dial(ctx, c.opts.Addr)
	}
	if c.opts.Addr == "" {
		return c.dialRelay(ctx)
	}
	dctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan dialed, 2)
	go func() {
		conn, err := c.dialer.Dial(dctx, c.opts.Addr)
		results <- dialed{conn, err}
	}()
	go func() {
		conn, err := c.dialRelay(dctx)
		results <- dialed{conn, err}
	}()
	var errs []error
	for i := range 2 {
		r := <-results
		if r.err == nil {
			go func(left int) {
				for range left {
					if o := <-results; o.conn != nil {
						_ = o.conn.CloseWithError(0, "another path won")
					}
				}
			}(1 - i)
			return r.conn, nil
		}
		errs = append(errs, r.err)
	}
	return nil, errors.Join(errs...)
}

func (c *Client) dialRelay(ctx context.Context) (transport.Conn, error) {
	node := c.opts.Node
	wctx, cancel := context.WithTimeout(ctx, relayWait)
	err := c.paths.WaitUp(wctx)
	cancel()
	if err != nil {
		return nil, errfmt.Errorf("cannot connect to a relay of %s: %w", node, err)
	}
	start := time.Now()
	dctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() {
		for {
			changed := c.paths.Changed()
			if g, ok := c.paths.Gone(node); ok && !g.At.Before(start) {
				stop(goneError(g))
				return
			}
			select {
			case <-changed:
			case <-dctx.Done():
				return
			}
		}
	}()
	conn, err := c.dialer.DialPacket(dctx, c.pt, reach.NodeAddr{Node: node})
	if err == nil {
		select {
		case <-conn.HandshakeComplete():
			return conn, nil
		case <-conn.Context().Done():
			err = transport.Cause(conn)
		case <-dctx.Done():
			_ = conn.CloseWithError(0, "")
		}
	}
	if cause := context.Cause(dctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return nil, cause
	}
	return nil, err
}

func goneError(g reach.Gone) error {
	host := relayHost(g.URL)
	switch g.Reason {
	case relay.GoneNotHomed:
		return errfmt.Errorf("the server is not connected to the relay %s. Make sure that tuios server runs there with this relay in [trp.reach]", host)
	case relay.GoneTicketRefused:
		return errfmt.Errorf("the relay %s refused the ticket for the server. Connect to the server once by its address to get a new ticket", host)
	default:
		return errfmt.Errorf("the relay %s cannot reach the server: %s", host, g.Reason)
	}
}

func relayHost(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

func (c *Client) pathText(conn transport.Conn) string {
	if c.paths == nil {
		return ""
	}
	na, ok := conn.RemoteAddr().(reach.NodeAddr)
	if !ok {
		return ", direct"
	}
	if via := c.paths.Route(na.Node); via != "" {
		return " through the relay " + via
	}
	return " through a relay"
}
