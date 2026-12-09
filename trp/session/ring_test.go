package session

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// A ring allocates only the output a pane wrote, and keeps the right bytes
// when it grows and when it wraps. Before, each ring took its full size at
// once, so an attach to many quiet panes held megabytes per pane.
func TestOutputRingAllocatesAsOutputArrives(t *testing.T) {
	const size = 1 << 20
	r := NewOutputRing(size)
	if _, err := r.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got := cap(r.buf); got > ringMinGrow {
		t.Fatalf("a ring that holds 5 bytes allocated %d bytes", got)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	ref := []byte("hello")
	for len(ref) < 3*size {
		chunk := make([]byte, rng.IntN(200<<10)+1)
		for i := range chunk {
			chunk[i] = byte(rng.IntN(256))
		}
		if _, err := r.Write(chunk); err != nil {
			t.Fatal(err)
		}
		ref = append(ref, chunk...)
		want := ref[max(0, len(ref)-size):]
		got, at, _ := r.ReadAt(make([]byte, 0, size), 0)
		if at != uint64(len(ref)-len(want)) || !bytes.Equal(got, want) {
			t.Fatalf("after %d bytes the ring holds the wrong bytes from %d", len(ref), at)
		}
	}
	if got := cap(r.buf); got != size {
		t.Fatalf("a full ring holds %d bytes, want %d", got, size)
	}
}
