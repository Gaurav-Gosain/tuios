package federation

import (
	"bufio"
	"context"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const (
	bulkLanesMax   = 4
	carrierIdle    = 30 * time.Second
	carrierBackoff = time.Minute
)

type carrier struct {
	tr    Transport
	m     *mux
	users int
	idle  *time.Timer
}

func (c *carrier) alive() bool {
	select {
	case <-c.m.Done():
		return false
	default:
		return true
	}
}

func (c *carrier) close() {
	if c.idle != nil {
		c.idle.Stop()
	}
	_ = c.m.Close()
	_ = c.tr.Close()
}

type laneStream struct {
	io.ReadWriteCloser
	once sync.Once
	done func()
}

func (s *laneStream) Close() error {
	err := s.ReadWriteCloser.Close()
	s.once.Do(s.done)
	return err
}

// BulkLanes is how many separate connections a copy to host can spread its
// bulk streams over. It is 1 for a host that links over TRP, or that is not
// up. Each connection past the first is its own ssh process, opened when a
// copy asks for it and closed when no copy has used it for a while.
func (m *Manager) BulkLanes(host string) int {
	l := m.link(host)
	if l == nil || l.host.Transport == TransportTRP {
		return 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.mux.(*mux); !ok {
		return 1
	}
	return bulkLanesMax
}

// OpenBulk opens a bulk stream to the daemon on host over lane, a number
// below BulkLanes. Lane 0 is the link itself. A lane that cannot be opened
// falls back to the link, so a copy that asks for lanes never fails for
// lack of one.
func (m *Manager) OpenBulk(ctx context.Context, host string, lane int) (io.ReadWriteCloser, error) {
	info := StreamOpen{Bulk: true}
	if lane <= 0 || lane >= bulkLanesMax {
		return m.OpenConnectionAs(ctx, host, info)
	}
	l := m.link(host)
	if l == nil {
		return m.OpenConnectionAs(ctx, host, info)
	}
	if s := l.openLane(ctx, lane-1, info); s != nil {
		return s, nil
	}
	return m.OpenConnectionAs(ctx, host, info)
}

func (l *link) openLane(ctx context.Context, i int, info StreamOpen) io.ReadWriteCloser {
	l.laneMu[i].Lock()
	defer l.laneMu[i].Unlock()
	l.mu.Lock()
	if _, ok := l.mux.(*mux); !ok || l.host.Transport == TransportTRP {
		l.mu.Unlock()
		return nil
	}
	c := l.carriers[i]
	if c != nil && !c.alive() {
		c.close()
		l.carriers[i], c = nil, nil
	}
	if c == nil && l.opts.now().Sub(l.carrierFailed) < carrierBackoff {
		l.mu.Unlock()
		return nil
	}
	h := l.host
	if h.Command == "" && l.resolved != "" {
		h.Command = l.resolved
	}
	l.mu.Unlock()

	if c == nil {
		var err error
		c, err = l.dialCarrier(ctx, h)
		if err != nil {
			l.mu.Lock()
			l.carrierFailed = l.opts.now()
			l.mu.Unlock()
			l.logf("host %s: a second connection for copies did not open, so copies use the link: %v", l.host.Name, err)
			return nil
		}
		l.mu.Lock()
		if l.mux == nil {
			l.mu.Unlock()
			c.close()
			return nil
		}
		l.carriers[i] = c
		l.mu.Unlock()
	}

	l.mu.Lock()
	c.users++
	if c.idle != nil {
		c.idle.Stop()
		c.idle = nil
	}
	l.mu.Unlock()
	s, err := c.m.openStream(l.opts.connStallLimit, info)
	if err != nil {
		l.releaseLane(i, c)
		return nil
	}
	return &laneStream{ReadWriteCloser: s, done: func() { l.releaseLane(i, c) }}
}

func (l *link) releaseLane(i int, c *carrier) {
	l.mu.Lock()
	defer l.mu.Unlock()
	c.users--
	if c.users > 0 || l.carriers[i] != c {
		return
	}
	c.idle = time.AfterFunc(laneIdle(), func() {
		l.mu.Lock()
		if c.users > 0 || l.carriers[i] != c {
			l.mu.Unlock()
			return
		}
		l.carriers[i] = nil
		l.mu.Unlock()
		c.close()
	})
}

func laneIdle() time.Duration {
	if ms, err := strconv.Atoi(testknob.String("lane_idle_ms")); err == nil && ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return carrierIdle
}

func (l *link) dropCarriers() {
	l.mu.Lock()
	cs := l.carriers
	l.carriers = [bulkLanesMax - 1]*carrier{}
	l.mu.Unlock()
	for _, c := range cs {
		if c != nil {
			c.close()
		}
	}
}

func (l *link) dialCarrier(ctx context.Context, h Host) (*carrier, error) {
	h.fresh = true
	dctx, cancel := context.WithTimeout(ctx, h.connectTimeout())
	defer cancel()
	tr, err := l.opts.Dial(dctx, h)
	if err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(tr, 32<<10)
	got := make(chan error, 1)
	go func() {
		_, err := readPreamble(br)
		got <- err
	}()
	select {
	case err = <-got:
	case <-dctx.Done():
		err = dctx.Err()
	}
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	m := newMuxRW(br, tr, tr, func(s *Stream) { _ = s.Close() }, dialerFirstID)
	m.stallLimit = l.opts.stallLimit
	m.self = l.opts.Self
	go func() { _ = m.run() }()
	return &carrier{tr: tr, m: m}, nil
}
