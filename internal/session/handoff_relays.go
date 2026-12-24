package session

import (
	"context"
	"net"
	"sync"
	"time"
)

const relayDrainWait = time.Second

type hostRelays struct {
	mu  sync.Mutex
	all map[*hostRelay]struct{}
}

type hostRelay struct {
	host     string
	conn     net.Conn
	draining chan struct{}
	done     chan struct{}
}

func (h *hostRelays) add(host string, conn net.Conn) *hostRelay {
	r := &hostRelay{host: host, conn: conn, draining: make(chan struct{}), done: make(chan struct{})}
	h.mu.Lock()
	if h.all == nil {
		h.all = make(map[*hostRelay]struct{})
	}
	h.all[r] = struct{}{}
	h.mu.Unlock()
	return r
}

func (h *hostRelays) end(r *hostRelay) {
	h.mu.Lock()
	delete(h.all, r)
	h.mu.Unlock()
	close(r.done)
}

func (h *hostRelays) take() []*hostRelay {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*hostRelay, 0, len(h.all))
	for r := range h.all {
		if _, ok := r.conn.(interface{ CloseWrite() error }); ok {
			out = append(out, r)
			delete(h.all, r)
		}
	}
	return out
}

func (r *hostRelay) awaitClient(left <-chan struct{}) {
	if r == nil {
		return
	}
	select {
	case <-r.draining:
	default:
		return
	}
	select {
	case <-left:
	case <-time.After(relayDrainWait):
	}
}

func (d *Daemon) drainHostRelays(wait time.Duration) {
	relays := d.hostRelays.take()
	if len(relays) == 0 || d.federation == nil {
		return
	}
	ctx, cancel := context.WithTimeout(d.ctx, wait)
	defer cancel()
	hosts := make(map[string]struct{})
	for _, r := range relays {
		close(r.draining)
		_ = r.conn.(interface{ CloseWrite() error }).CloseWrite()
	}
	for _, r := range relays {
		select {
		case <-r.done:
			hosts[r.host] = struct{}{}
		case <-ctx.Done():
			LogBasic("A window that shows %s did not close in %s before the live upgrade.", r.host, wait)
		}
	}
	var wg sync.WaitGroup
	for host := range hosts {
		wg.Go(func() { _, _ = d.federation.Call(ctx, host, "hello", nil) })
	}
	wg.Wait()
}
