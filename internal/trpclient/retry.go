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
	if c.Down() == 0 || c.opts.Dial != nil || c.hasRelays() || c.dialer.NoQUIC {
		return c.open(ctx, false)
	}
	return c.retryDirect(ctx, func(ctx context.Context) (transport.Conn, error) {
		return dial(ctx, &transport.Dialer{Pin: c.opts.Pin, NoTCP: c.dialer.NoTCP, Net: c.dialer.Net}, c.opts.Addr)
	})
}

func (c *Client) retryDirect(ctx context.Context, open func(context.Context) (transport.Conn, error)) (transport.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		conn transport.Conn
		err  error
	}
	results := make(chan result)
	active := 0
	start := func() {
		if active >= 6 {
			return
		}
		active++
		go func() {
			attempt, end := context.WithTimeout(ctx, 3*time.Second)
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
	tick := time.NewTicker(retryGap)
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
