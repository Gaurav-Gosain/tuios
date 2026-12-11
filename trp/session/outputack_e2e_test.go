package session

import (
	"testing"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
)

// TestE2EInputAckRidesThePaneOutput: an InputAck that the server puts on the
// pane output reaches the client before the output after it.
func TestE2EInputAckRidesThePaneOutput(t *testing.T) {
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	ring := NewOutputRing(1 << 10)
	_, _ = ring.Write([]byte("ab"))
	asked := 0
	go func() {
		st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: "p"}, nil)
		if err != nil {
			return
		}
		_ = ServePaneOutputRefs(ctx, st, PaneOutputServe{Pane: "p", Ring: ring, InputAck: func() (uint64, bool) {
			asked++
			return 7, asked == 1
		}})
	}()
	_, st, err := AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	po, err := ReadPaneOutput(st)
	if err != nil {
		t.Fatal(err)
	}
	var acks []uint64
	po.InputAck = func(seq uint64) {
		if len(po.buf) != 0 || po.Seq != 0 {
			t.Errorf("ack %d came after output, at %d", seq, po.Seq)
		}
		acks = append(acks, seq)
	}
	buf := make([]byte, 16)
	n, err := po.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "ab" || len(acks) != 1 || acks[0] != 7 {
		t.Fatalf("got %q with acks %v, want ab with [7]", buf[:n], acks)
	}
}
