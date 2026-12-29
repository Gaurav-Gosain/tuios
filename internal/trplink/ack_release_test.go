package trplink

import (
	"runtime"
	"testing"
	"weak"
)

func TestAckReleasesFrameData(t *testing.T) {
	budget := NewBudget(2 * MaxPart)
	out := NewSharedOutbox(2*MaxPart, budget)
	if err := out.Add(Message{Data: make([]byte, MaxPart+1)}); err != nil {
		t.Fatal(err)
	}
	ref := weak.Make(&out.held[0].Data[0])
	out.Ack(1)
	runtime.GC()
	if ref.Value() != nil {
		t.Error("The outbox still holds the data of the acknowledged frame.")
	}
	frames, _, err := out.after(1)
	if err != nil || len(frames) != 1 || len(frames[0].Data) != 1 || budget.Used() != 1 {
		t.Fatal("The outbox must keep the last byte for replay.")
	}
}
