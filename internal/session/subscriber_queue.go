package session

import (
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
)

const queueTrimAfter = time.Second

type ptyQueue struct {
	ring.Queue[ptyChunk]
	batchMu   sync.Mutex
	batchCap  int
	batchKept time.Duration
}

func (q *ptyQueue) noteBatch(capacity int, kept time.Duration) {
	q.batchMu.Lock()
	q.batchCap = capacity
	if kept > 0 {
		q.batchKept = kept
	}
	q.batchMu.Unlock()
}

func (q *ptyQueue) heldBatch() (capacity int, kept time.Duration) {
	q.batchMu.Lock()
	defer q.batchMu.Unlock()
	return q.batchCap, q.batchKept
}

func newSubscriber() *ptySubscriber {
	sub := &ptySubscriber{}
	sub.out.Init()
	sub.gfxWake = make(chan struct{}, 1)
	return sub
}
