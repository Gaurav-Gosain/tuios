package session

import (
	"sync"
	"time"
)

const (
	listingLookWait  = 250 * time.Millisecond
	worktreeLookWait = time.Second
)

type diskLook struct {
	mu    sync.Mutex
	over  chan struct{}
	since time.Time
}

func (k *diskLook) run(limit time.Duration, look func()) bool {
	for began := time.Now(); ; {
		k.mu.Lock()
		over, mine := k.over, k.over == nil
		if mine {
			over = make(chan struct{})
			k.over, k.since = over, time.Now()
			go func() {
				look()
				k.mu.Lock()
				k.over = nil
				k.mu.Unlock()
				close(over)
			}()
		}
		late := k.since.Add(limit)
		k.mu.Unlock()
		if last := began.Add(limit); !mine && last.Before(late) {
			late = last
		}
		if !doneIn(over, time.Until(late)) {
			return false
		}
		if mine {
			return true
		}
	}
}
