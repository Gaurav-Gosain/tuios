package terminal

import (
	"math/rand/v2"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
)

// TestOutputQueueAgreesWithASliceModel drives a pane's output queue and a
// plain slice through the same seeded run of pushes and pops. The bursts are
// long enough to fill the queue to its bound and to make it grow while its
// oldest chunk sits in the middle of the array, which is where a ring loses or
// reorders chunks. Every pop and every refused push must agree with the slice.
// It then checks the trim, the close and the wake token on their own.
func TestOutputQueueAgreesWithASliceModel(t *testing.T) {
	q := newOutputQueue()
	if c := cap(q.Wake()); c != 1 {
		t.Fatalf("a new queue's wake channel has %d slots, want 1", c)
	}
	if _, ok, closed := q.Pop(); ok || closed {
		t.Fatalf("pop on a new queue reported ok=%v closed=%v, want neither", ok, closed)
	}
	q.Trim()
	if q.Oversized() {
		t.Fatal("a new queue reports oversized after a trim")
	}

	var model []uint64
	next := uint64(1)
	drainWake := func() {
		select {
		case <-q.Wake():
		default:
		}
	}
	push := func() {
		wasEmpty := len(model) == 0
		if wasEmpty {
			drainWake()
		}
		accepted := q.Push(outputChunk{epoch: next})
		if want := len(model) < ring.QueueSlots; accepted != want {
			t.Fatalf("push of chunk %d with %d queued reported %v, want %v", next, len(model), accepted, want)
		}
		if accepted {
			model = append(model, next)
			if wasEmpty {
				select {
				case <-q.Wake():
				default:
					t.Fatalf("push of chunk %d into an empty queue left no token on wake", next)
				}
				select {
				case <-q.Wake():
					t.Fatalf("push of chunk %d into an empty queue left more than one token on wake", next)
				default:
				}
			}
		}
		next++
	}
	pop := func() {
		c, ok, closed := q.Pop()
		if closed {
			t.Fatal("pop on an open queue reported closed")
		}
		if len(model) == 0 {
			if ok {
				t.Fatalf("pop on an empty queue returned chunk %d", c.epoch)
			}
			return
		}
		if !ok {
			t.Fatalf("pop found nothing with %d queued", len(model))
		}
		if c.epoch != model[0] {
			t.Fatalf("pop returned chunk %d, want %d", c.epoch, model[0])
		}
		model = model[1:]
	}
	checkLen := func() {
		if got := q.Len(); got != len(model) {
			t.Fatalf("len is %d, want %d", got, len(model))
		}
	}

	const minOps = 200_000
	rng := rand.New(rand.NewPCG(0x6f75747075, 0x71756575))
	ops, refused, trims := 0, 0, 0
	for ops < minOps {
		switch r := rng.IntN(10); {
		case r < 6:
			for range 1 + rng.IntN(max(ring.QueueKeep, 2*len(model))) {
				if len(model) == ring.QueueSlots {
					refused++
				}
				push()
				ops++
				checkLen()
			}
		case r < 9:
			for range 1 + rng.IntN(len(model)+1) {
				pop()
				ops++
				checkLen()
			}
		default:
			for len(model) > 0 {
				pop()
				ops++
			}
			checkLen()
			q.Trim()
			trims++
			push()
			ops++
			if q.Oversized() {
				t.Fatalf("after a trim the next push did not start a %d-slot array", ring.QueueKeep)
			}
		}
	}
	t.Logf("%d operations, %d pushes refused at the bound, %d trims", ops, refused, trims)
	if refused == 0 {
		t.Fatal("the run never pushed into a full queue, so it did not test the bound")
	}
	if trims == 0 {
		t.Fatal("the run never trimmed, so the ring grew only once")
	}

	for len(model) < ring.QueueSlots {
		push()
	}
	for len(model) > 0 {
		pop()
	}
	checkLen()
	if !q.Oversized() {
		t.Fatalf("a queue that held %d chunks and emptied does not report oversized", ring.QueueSlots)
	}
	q.Trim()
	push()
	if q.Oversized() {
		t.Fatalf("after a trim the next push did not start a %d-slot array", ring.QueueKeep)
	}
	pop()

	for range 4 * ring.QueueKeep {
		push()
	}
	if !q.Oversized() {
		t.Fatalf("a queue holding %d chunks does not report oversized", 4*ring.QueueKeep)
	}
	q.Trim()
	if !q.Oversized() {
		t.Fatal("a trim let the array of a queue that still holds chunks go")
	}
	checkLen()
	for len(model) > 0 {
		pop()
	}

	for range 3 {
		push()
	}
	q.Close()
	if q.Push(outputChunk{epoch: next}) {
		t.Fatal("a closed queue took a chunk")
	}
	checkLen()
	for len(model) > 0 {
		c, ok, closed := q.Pop()
		if !ok || closed {
			t.Fatalf("pop on a closed queue holding %d chunks reported ok=%v closed=%v", len(model), ok, closed)
		}
		if c.epoch != model[0] {
			t.Fatalf("pop on a closed queue returned chunk %d, want %d", c.epoch, model[0])
		}
		model = model[1:]
	}
	if _, ok, closed := q.Pop(); ok || !closed {
		t.Fatalf("pop on a closed and emptied queue reported ok=%v closed=%v, want ok=false closed=true", ok, closed)
	}
}

// TestOutputQueueIsOversizedOnceItGrowsPastSixteenSlots holds the size at
// which a drained queue is worth trimming. The ring starts at 16 slots and
// doubles, so 16 chunks fit the first array and the 17th makes it 32 slots,
// which is larger than the 16 a queue keeps.
func TestOutputQueueIsOversizedOnceItGrowsPastSixteenSlots(t *testing.T) {
	q := newOutputQueue()
	for i := range ring.QueueKeep {
		if !q.Push(outputChunk{epoch: uint64(i + 1)}) {
			t.Fatalf("push of chunk %d into an open queue was refused", i+1)
		}
	}
	if q.Oversized() {
		t.Fatalf("a queue holding %d chunks reports oversized, want its first %d-slot array",
			ring.QueueKeep, ring.QueueKeep)
	}
	if !q.Push(outputChunk{epoch: ring.QueueKeep + 1}) {
		t.Fatalf("push of chunk %d into an open queue was refused", ring.QueueKeep+1)
	}
	if !q.Oversized() {
		t.Fatalf("a queue holding %d chunks does not report oversized", ring.QueueKeep+1)
	}
	for range ring.QueueKeep + 1 {
		if _, ok, _ := q.Pop(); !ok {
			t.Fatal("pop found nothing in a queue that still held chunks")
		}
	}
	if !q.Oversized() {
		t.Fatalf("a queue that grew to hold %d chunks and emptied does not report oversized", ring.QueueKeep+1)
	}
	q.Trim()
	if q.Oversized() {
		t.Fatal("an emptied queue still reports oversized after a trim")
	}
}
