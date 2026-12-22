package federation

import (
	"bufio"
	"context"
	"errors"
	"io"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const (
	bulkLanesMax   = 8
	sshLanes       = 4
	carrierIdle    = 30 * time.Second
	carrierBackoff = time.Minute
	laneTarget     = 200e6
	quicWindow     = 15 << 20
	lossSample     = 2000
	lossUnknownRTT = 10 * time.Millisecond
)

// PathStats is what a link knows about its path: the smoothed round trip
// time, and the packets it sent and declared lost since it opened.
type PathStats struct {
	RTT        time.Duration
	Sent, Lost uint64
}

// PathStater is a StreamLink that reports PathStats.
type PathStater interface {
	PathStats() PathStats
}

type carrier struct {
	open  func(stall time.Duration, info StreamOpen) (io.ReadWriteCloser, error)
	done  <-chan struct{}
	shut  func()
	users int
	idle  *time.Timer
}

func (c *carrier) alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *carrier) close() {
	if c.idle != nil {
		c.idle.Stop()
	}
	c.shut()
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
// bulk streams over, 1 for a host that is not up. An ssh host gets 4, since
// one ssh channel carries at most 2 MB a round trip. A TRP host gets as many
// as it takes for the path's round trip time and loss to carry 200 MB/s, at
// most 8, and 4 on a path of 10 ms or more whose loss is not known yet. Each connection past the first is opened when a copy asks for it
// and closed when no copy has used it for a while.
func (m *Manager) BulkLanes(host string) int {
	l := m.link(host)
	if l == nil {
		return 1
	}
	l.mu.Lock()
	ls := l.mux
	l.mu.Unlock()
	switch ls := ls.(type) {
	case *mux:
		return sshLanes
	case streamLinks:
		if n, err := strconv.Atoi(testknob.String("trp_lanes")); err == nil && n > 0 {
			return min(n, bulkLanesMax)
		}
		if ps, ok := ls.StreamLink.(PathStater); ok {
			return lanesFor(ps.PathStats())
		}
	}
	return 1
}

func lanesFor(st PathStats) int {
	if st.RTT <= 0 {
		return 1
	}
	each := quicWindow / st.RTT.Seconds()
	if st.Sent < lossSample && st.RTT >= lossUnknownRTT {
		return sshLanes
	}
	if st.Sent >= lossSample && st.Lost > 0 {
		p := float64(st.Lost) / float64(st.Sent)
		each = min(each, 1.22*1200/(st.RTT.Seconds()*math.Sqrt(p)))
	}
	return min(max(int(math.Ceil(laneTarget/each)), 1), bulkLanesMax)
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
	if l.mux == nil {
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
	s, err := c.open(l.opts.connStallLimit, info)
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
	if h.Transport == TransportTRP {
		if l.opts.DialStreams == nil {
			return nil, errors.New("this build cannot reach a host over TRP")
		}
		sl, err := l.opts.DialStreams(dctx, h)
		if err != nil {
			return nil, err
		}
		s := streamLinks{sl, l.opts.Self}
		return &carrier{open: s.openStream, done: sl.Done(), shut: func() { _ = sl.Close() }}, nil
	}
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
	return &carrier{open: m.openStream, done: m.Done(), shut: func() {
		_ = m.Close()
		_ = tr.Close()
	}}, nil
}
