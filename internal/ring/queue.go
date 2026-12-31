// Package ring holds the bounded queues and byte rings that carry pane output
// inside tuios.
package ring

import "sync"

// QueueSlots is the most items a Queue holds. Push refuses more.
const QueueSlots = 4096

// QueueKeep is the size of the backing array a Queue starts with and keeps
// after Trim.
const QueueKeep = 16

type queueBase struct {
	mu     sync.Mutex
	head   int
	n      int
	closed bool
	wake   chan struct{}
}

func (q *queueBase) Init() {
	q.wake = make(chan struct{}, 1)
}

func (q *queueBase) Wake() <-chan struct{} {
	return q.wake
}

func (q *queueBase) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.n
}

func (q *queueBase) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.Signal()
}

func (q *queueBase) Signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Queue is a bounded first-in, first-out queue for one producer and one
// consumer. The consumer waits on Wake, which signals when the queue goes from
// empty to holding an item, and when it closes. Call Init before use.
type Queue[T any] struct {
	queueBase
	buf []T
}

// Push adds v. It returns false when the queue is closed or full.
func (q *Queue[T]) Push(v T) bool {
	q.mu.Lock()
	if q.closed || q.n == QueueSlots {
		q.mu.Unlock()
		return false
	}
	if q.n == len(q.buf) {
		q.grow()
	}
	q.buf[(q.head+q.n)&(len(q.buf)-1)] = v
	q.n++
	first := q.n == 1
	q.mu.Unlock()
	if first {
		q.Signal()
	}
	return true
}

func (q *Queue[T]) grow() {
	next := make([]T, max(QueueKeep, 2*len(q.buf)))
	if q.n > 0 {
		k := copy(next, q.buf[q.head:])
		copy(next[k:], q.buf[:q.head])
	}
	q.buf, q.head = next, 0
}

// Pop takes the oldest item. ok is false when the queue is empty, and closed
// is true when it is also closed.
func (q *Queue[T]) Pop() (v T, ok, closed bool) {
	q.mu.Lock()
	if q.n == 0 {
		closed = q.closed
		q.mu.Unlock()
		return v, false, closed
	}
	var zero T
	v = q.buf[q.head]
	q.buf[q.head] = zero
	q.head = (q.head + 1) & (len(q.buf) - 1)
	q.n--
	if q.n == 0 {
		q.head = 0
	}
	q.mu.Unlock()
	return v, true, false
}

// Oversized reports whether the backing array is larger than QueueKeep.
func (q *Queue[T]) Oversized() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.buf) > QueueKeep
}

// Trim drops an oversized backing array when the queue is empty.
func (q *Queue[T]) Trim() {
	q.mu.Lock()
	if q.n == 0 && len(q.buf) > QueueKeep {
		q.buf, q.head = nil, 0
	}
	q.mu.Unlock()
}

// Slots returns the size of the backing array.
func (q *Queue[T]) Slots() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.buf)
}
