package trpclient

import (
	"context"
	"errors"
	"net"
	"slices"
	"time"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

const retryGap = 550 * time.Millisecond
const relayRetryGap = 180 * time.Millisecond

func (c *Client) wakeRetry() {
	select {
	case c.retryNow <- struct{}{}:
	default:
	}
}

func (c *Client) waitRetry(wait time.Duration) {
	t := time.NewTimer(wait)
	defer t.Stop()
	var change <-chan time.Time
	var before []string
	if wait > retryGap {
		tick := time.NewTicker(retryGap)
		defer tick.Stop()
		change = tick.C
		before = localAddresses()
	}
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.retryNow:
			return
		case <-t.C:
			return
		case <-change:
			if after := localAddresses(); after != nil && !slices.Equal(before, after) {
				return
			}
		}
	}
}

func localAddresses() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	names := make([]string, len(addrs))
	for i, a := range addrs {
		names[i] = a.String()
	}
	slices.Sort(names)
	return names
}

func (c *Client) openSession(ctx context.Context) (transport.Conn, error) {
	if c.Down() == 0 || c.opts.Dial != nil || c.dialer.NoQUIC {
		return c.open(ctx, false)
	}
	if c.hasRelays() {
		return c.retryDirect(ctx, c.dialPaths)
	}
	return c.retryDirect(ctx, func(ctx context.Context) (transport.Conn, error) {
		return dial(ctx, c.freshDialer(), c.opts.Addr)
	})
}

func (c *Client) freshDialer() *transport.Dialer {
	d := c.dialer
	return &transport.Dialer{Pin: d.Pin, ServerName: d.ServerName, NoTCP: d.NoTCP, NoQUIC: d.NoQUIC, Net: d.Net, RaceDelay: d.RaceDelay}
}

func (c *Client) retryDirect(ctx context.Context, open func(context.Context) (transport.Conn, error)) (transport.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		conn transport.Conn
		err  error
	}
	results := make(chan result)
	gap := retryGap
	if c.hasRelays() {
		gap = relayRetryGap
	}
	active := 0
	long := time.Time{}
	start := func() {
		if active >= 6 {
			return
		}
		active++
		limit := 3 * time.Second
		if gap == relayRetryGap {
			if time.Since(long) >= limit {
				long = time.Now()
			} else {
				limit = 5 * gap
			}
		}
		go func() {
			attempt, end := context.WithTimeout(ctx, limit)
			defer end()
			conn, err := open(attempt)
			select {
			case results <- result{conn, err}:
			case <-ctx.Done():
				if conn != nil {
					_ = conn.CloseWithError(session.CodeOK, "")
				}
			}
		}()
	}
	start()
	tick := time.NewTicker(gap)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.retryNow:
			start()
		case <-tick.C:
			if c.Down() < slowRetryAfter {
				start()
			}
		case r := <-results:
			active--
			if r.err == nil || active == 0 || errors.Is(r.err, transport.ErrPinMismatch) || errors.Is(r.err, transport.ErrDialRefused) {
				return r.conn, r.err
			}
		}
	}
}
