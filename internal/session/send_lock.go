package session

import (
	"sync"
	"sync/atomic"
)

type sendLock struct {
	state atomic.Int64
	mu    sync.Mutex
	small []chan struct{}
	bulk  []chan struct{}
}

func (l *sendLock) Lock() { l.lock(false) }

func (l *sendLock) LockSmall() { l.lock(true) }

func (l *sendLock) TryLock() bool { return l.state.CompareAndSwap(0, 1) }

func (l *sendLock) lock(small bool) {
	if l.state.CompareAndSwap(0, 1) {
		return
	}
	l.mu.Lock()
	if s := l.state.Add(2); s&1 == 0 {
		l.state.Add(1 - 2)
		l.mu.Unlock()
		return
	}
	ch := make(chan struct{})
	if small {
		l.small = append(l.small, ch)
	} else {
		l.bulk = append(l.bulk, ch)
	}
	l.mu.Unlock()
	<-ch
}

func (l *sendLock) Unlock() {
	if l.state.CompareAndSwap(1, 0) {
		return
	}
	l.mu.Lock()
	var next chan struct{}
	switch {
	case len(l.small) > 0:
		next, l.small = l.small[0], l.small[1:]
	case len(l.bulk) > 0:
		next, l.bulk = l.bulk[0], l.bulk[1:]
	}
	if next == nil {
		l.state.Add(-1)
		l.mu.Unlock()
		return
	}
	l.state.Add(-2)
	l.mu.Unlock()
	close(next)
}

func (l *sendLock) Waiting() int { return int(l.state.Load() >> 1) }
