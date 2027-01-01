package session

import (
	"context"
	"sync"
)

const (
	transferMaxSmall       = 32
	transferMaxSmallWrites = linkWriteStreamsMax - 1
)

type writeGate struct {
	mu    sync.Mutex
	large int
	small int
	freed chan struct{}
}

func (g *writeGate) add(large, small int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.large += large
	g.small += small
	if g.freed != nil && large+small < 0 {
		close(g.freed)
		g.freed = nil
	}
}

func (g *writeGate) enter(ctx context.Context) error {
	for {
		g.mu.Lock()
		if g.small < max(1, min(transferMaxSmallWrites, linkWriteStreamsMax-g.large)) {
			g.small++
			g.mu.Unlock()
			return nil
		}
		if g.freed == nil {
			g.freed = make(chan struct{})
		}
		freed := g.freed
		g.mu.Unlock()
		select {
		case <-freed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (m *transferManager) writeStreams(j *transferJob) int {
	if j.dst.Host == "" {
		return 0
	}
	if m.d.federation == nil {
		return 1
	}
	return max(1, m.d.federation.BulkLanes(j.src.Host+j.dst.Host))
}

func (m *transferManager) takeTurn(ctx context.Context, j *transferJob, info statResult, slot *func()) error {
	small := !info.isDir && info.size <= treeSmallMax && j.opts.RateLimit == 0
	if !small {
		(*slot)()
		*slot = func() {}
		select {
		case m.running <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		n := m.writeStreams(j)
		m.writes.add(n, 0)
		*slot = func() {
			m.writes.add(-n, 0)
			<-m.running
		}
	}
	j.set(func(j *transferJob) {
		j.small = small
		if j.state != transferVerifying {
			j.to(transferRunning)
		}
		j.errText, j.errCode = "", ""
	})
	m.note(j, false)
	return ctx.Err()
}

func (m *transferManager) writeTurn(ctx context.Context, j *transferJob, dst fileEnd) (func(), error) {
	if !j.small || dst.local() {
		return func() {}, nil
	}
	if err := m.writes.enter(ctx); err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() { m.writes.add(0, -1) }), nil
}
