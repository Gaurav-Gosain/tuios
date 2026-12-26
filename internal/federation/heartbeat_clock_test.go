package federation

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"time"
)

func TestHeartbeatFrameClock(t *testing.T) {
	var wire bytes.Buffer
	if err := writeFrame(&wire, frameClose, 1, nil); err != nil {
		t.Fatal(err)
	}
	m := newMuxRW(&wire, io.Discard, io.NopCloser(&wire), nil, dialerFirstID)
	if err := m.run(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	live := &mux{}
	live.lastRead.Store(m.lastRead.Load())
	const interval = time.Minute
	if live.lastRead.Load() == 0 || !live.alive(interval) || live.quietCheckIn(interval) <= 0 || live.quietCheckIn(interval) > interval {
		t.Fatalf("a fresh frame did not defer the probe for at most %s", interval)
	}
	start := live.lastRead.Load()
	if live.readSince(start) || !live.readSince(start-1) {
		t.Fatal("only a frame after the start of a probe can count as a reply")
	}
	live.lastRead.Add(-int64(interval))
	if live.alive(interval) || live.quietCheckIn(interval) != 0 {
		t.Fatal("the link did not probe after a full interval of silence")
	}
}
