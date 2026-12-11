package transport

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
)

type stallProbe struct {
	c    *quic.Conn
	base time.Time

	lastWrite atomic.Int64
	rxAtWrite atomic.Uint64
	armed     atomic.Bool
	busy      atomic.Bool

	mu      sync.Mutex
	timer   *time.Timer
	silent  time.Time
	stallRx uint64
}

const (
	stallMaxAckDelay = 25 * time.Millisecond
	stallMinEvery    = 20 * time.Millisecond
	stallMaxEvery    = 250 * time.Millisecond
	stallFastFor     = 30 * time.Second
	stallSlowEvery   = time.Second
)

func newStallProbe(c *quic.Conn) *stallProbe { return &stallProbe{c: c, base: time.Now()} }

func (p *stallProbe) wrote() {
	if p == nil {
		return
	}
	p.rxAtWrite.Store(p.c.ConnectionStats().PacketsReceived)
	p.lastWrite.Store(int64(time.Since(p.base)))
	if !p.armed.CompareAndSwap(false, true) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.silent = time.Time{}
	p.reset(stallWait(p.c.ConnectionStats()))
}

func stallWait(st quic.ConnectionStats) time.Duration {
	return max(2*st.SmoothedRTT, 30*time.Millisecond) + stallMaxAckDelay
}

func (p *stallProbe) reset(d time.Duration) {
	if p.timer == nil {
		p.timer = time.AfterFunc(d, p.check)
		return
	}
	p.timer.Reset(d)
}

func (p *stallProbe) check() {
	if p.c.Context().Err() != nil {
		return
	}
	st := p.c.ConnectionStats()
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if p.silent.IsZero() {
		wrote := p.lastWrite.Load()
		since := time.Duration(int64(now.Sub(p.base)) - wrote)
		if wait := stallWait(st); since < wait {
			p.reset(wait - since)
			return
		}
		if st.PacketsReceived != p.rxAtWrite.Load() {
			p.armed.Store(false)
			if p.lastWrite.Load() != wrote && p.armed.CompareAndSwap(false, true) {
				p.reset(stallWait(st))
			}
			return
		}
		p.silent, p.stallRx = now, st.PacketsReceived
	} else if st.PacketsReceived != p.stallRx {
		p.silent = time.Time{}
		p.armed.Store(false)
		p.send()
		return
	}
	every := min(max(st.SmoothedRTT/2, stallMinEvery), stallMaxEvery)
	if now.Sub(p.silent) > stallFastFor {
		every = stallSlowEvery
	}
	p.reset(every)
	p.send()
}

func (p *stallProbe) send() {
	if p.busy.CompareAndSwap(false, true) {
		go func() {
			_ = p.c.SendDatagram(nil)
			p.busy.Store(false)
		}()
	}
}

func (p *stallProbe) stop() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.timer != nil {
		p.timer.Stop()
	}
	p.mu.Unlock()
}
