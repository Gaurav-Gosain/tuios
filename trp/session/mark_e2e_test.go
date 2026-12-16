package session

import (
	"slices"
	"testing"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
)

func serveRing(t *testing.T, ring *OutputRing, from uint64) *PaneOutput {
	t.Helper()
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	go func() {
		st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: "p"}, nil)
		if err != nil {
			return
		}
		_ = ServePaneOutputRefs(ctx, st, PaneOutputServe{Pane: "p", Ring: ring, Seq: from})
	}()
	_, st, err := AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	po, err := ReadPaneOutput(st)
	if err != nil {
		t.Fatal(err)
	}
	return po
}

func readN(t *testing.T, po *PaneOutput, n int) string {
	t.Helper()
	var got []byte
	buf := make([]byte, 16)
	for len(got) < n {
		k, err := po.Read(buf)
		if err != nil {
			t.Fatalf("read after %q: %v", got, err)
		}
		got = append(got, buf[:k]...)
	}
	return string(got)
}

// TestE2EMarksRideThePaneOutput: a mark reaches the client at its offset, in
// order with the bytes, and a client that reads no marks gets the same bytes.
func TestE2EMarksRideThePaneOutput(t *testing.T) {
	fill := func() *OutputRing {
		ring := NewOutputRing(1 << 10)
		_, _ = ring.Write([]byte("ab"))
		ring.AddMark()
		_, _ = ring.Write([]byte("cd"))
		ring.AddMark()
		ring.AddMark()
		_, _ = ring.Write([]byte("e"))
		return ring
	}
	po := serveRing(t, fill(), 0)
	var marks []uint64
	po.Mark = func(at uint64) { marks = append(marks, at) }
	if got := readN(t, po, 5); got != "abcde" {
		t.Fatalf("got %q, want abcde", got)
	}
	if want := []uint64{2, 4, 4}; !slices.Equal(marks, want) {
		t.Fatalf("marks at %v, want %v", marks, want)
	}

	old := serveRing(t, fill(), 0)
	if got := readN(t, old, 5); got != "abcde" {
		t.Fatalf("a client that reads no marks got %q, want abcde", got)
	}
}

// TestE2EMarkAtTheStreamStartIsNotResent: a stream that starts at a mark's
// offset does not send that mark again, since it came on an earlier stream.
// A mark added there after the stream starts does go out.
func TestE2EMarkAtTheStreamStartIsNotResent(t *testing.T) {
	ring := NewOutputRing(1 << 10)
	_, _ = ring.Write([]byte("ab"))
	ring.AddMark()
	po := serveRing(t, ring, 2)
	var marks []uint64
	po.Mark = func(at uint64) { marks = append(marks, at) }
	ring.AddMark()
	_, _ = ring.Write([]byte("x"))
	if got := readN(t, po, 1); got != "x" {
		t.Fatalf("got %q, want x", got)
	}
	if want := []uint64{2}; !slices.Equal(marks, want) {
		t.Fatalf("marks at %v, want %v", marks, want)
	}
}
