package ring

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// The ring holds exactly the last Limit bytes of everything written, at every
// write size, through growth and wrap.
func TestBytesKeepsTheLastBytes(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, limit := range []int{1, 7, 1024, 4096, 64 << 10} {
		r := NewBytes(limit)
		var all []byte
		for step := range 2000 {
			p := make([]byte, rng.IntN(limit*2+3))
			for i := range p {
				p[i] = byte(rng.Uint32())
			}
			r.Write(p)
			all = append(all, p...)
			want := all[max(0, len(all)-limit):]
			if r.Len() != len(want) {
				t.Fatalf("limit %d step %d: holds %d bytes, want %d", limit, step, r.Len(), len(want))
			}
			if got := r.AppendTo(nil, 0, r.Len()); !bytes.Equal(got, want) {
				t.Fatalf("limit %d step %d: holds other bytes than the last %d written", limit, step, len(want))
			}
			if r.Cap() > limit {
				t.Fatalf("limit %d: array grew to %d", limit, r.Cap())
			}
			if len(all) > 4*limit {
				all = all[len(all)-limit:]
			}
			if n := r.Len(); n > 2 {
				from, to := rng.IntN(n), rng.IntN(n)
				if from > to {
					from, to = to, from
				}
				if got := r.AppendTo(nil, from, to); !bytes.Equal(got, want[from:to]) {
					t.Fatalf("limit %d step %d: bytes %d to %d differ", limit, step, from, to)
				}
			}
		}
	}
}

// A ring that only ever holds a little output keeps a small array.
// A pane that printed nothing hands off an empty ring, and the new daemon
// writes that empty slice into a ring with no array yet.
func TestBytesEmptyWriteOnANewRing(t *testing.T) {
	r := NewBytes(64 << 10)
	r.Write(nil)
	r.Write([]byte{})
	if r.Len() != 0 {
		t.Fatalf("Len = %d after empty writes, want 0", r.Len())
	}
	r.Write([]byte("hi"))
	if got := r.AppendTo(nil, 0, r.Len()); string(got) != "hi" {
		t.Fatalf("held %q, want %q", got, "hi")
	}
}

func TestBytesStartsSmall(t *testing.T) {
	r := NewBytes(64 << 10)
	r.Write([]byte("hello"))
	if r.Cap() != 1024 {
		t.Fatalf("a ring holding 5 bytes uses %d bytes, want 1024", r.Cap())
	}
}

func TestQueueOrderBoundAndClose(t *testing.T) {
	var q Queue[int]
	q.Init()
	for i := range QueueSlots {
		if !q.Push(i) {
			t.Fatalf("push %d refused", i)
		}
	}
	if q.Push(-1) {
		t.Fatal("a full queue took another item")
	}
	select {
	case <-q.Wake():
	default:
		t.Fatal("the first push did not signal")
	}
	for i := range QueueSlots / 2 {
		if v, ok, _ := q.Pop(); !ok || v != i {
			t.Fatalf("pop %d gave %d %v", i, v, ok)
		}
	}
	q.Close()
	if q.Push(1) {
		t.Fatal("a closed queue took an item")
	}
	for i := QueueSlots / 2; i < QueueSlots; i++ {
		if v, ok, _ := q.Pop(); !ok || v != i {
			t.Fatalf("pop %d after close gave %d %v", i, v, ok)
		}
	}
	if _, ok, closed := q.Pop(); ok || !closed {
		t.Fatal("an empty closed queue does not report closed")
	}
	if !q.Oversized() {
		t.Fatal("a queue that held 4096 items is not oversized")
	}
	q.Trim()
	if q.Oversized() {
		t.Fatal("trim kept the large array")
	}
}
