package federation

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

type heartbeatProbeClock struct {
	*mux
	start int64
}

func (*heartbeatProbeClock) openStream(time.Duration, StreamOpen) (io.ReadWriteCloser, error) {
	return nil, io.ErrClosedPipe
}

func (p *heartbeatProbeClock) readSince(start int64) bool {
	p.start = start
	return false
}

func heartbeatFrameStamp(t *testing.T) int64 {
	t.Helper()
	var wire bytes.Buffer
	if err := writeFrame(&wire, frameClose, 1, nil); err != nil {
		t.Fatal(err)
	}
	reader := newMuxRW(&wire, io.Discard, io.NopCloser(&wire), nil, dialerFirstID)
	if err := reader.run(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	return reader.lastRead.Load()
}

func TestHeartbeatClockDomain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wall := time.Now().UnixNano()
		stamp := heartbeatFrameStamp(t)
		if stamp == 0 || stamp == wall {
			t.Fatalf("Expected a nonzero elapsed tick. Got %d at Unix time %d.", stamp, wall)
		}

		p := &heartbeatProbeClock{mux: &mux{}}
		l := newLink(Host{}, Options{Heartbeat: DefaultHeartbeat, HeartbeatTimeout: DefaultHeartbeatTimeout})
		l.probe <- struct{}{}
		l.heartbeat(t.Context(), p, nil, func() {}, newSleepWatch().slept)
		if p.start != stamp {
			t.Fatalf("The probe started at %d. The frame arrived at %d.", p.start, stamp)
		}
		live := p.mux
		live.lastRead.Store(stamp)
		const quiet = DefaultHeartbeat
		if live.readSince(p.start) {
			t.Fatal("A frame at the probe start counted as later traffic.")
		}
		synctest.Sleep(time.Nanosecond)
		live.lastRead.Store(heartbeatFrameStamp(t))
		if !live.readSince(p.start) || !live.alive(quiet) || live.quietCheckIn(quiet) != quiet {
			t.Fatal("The later frame failed the ordering or quiet check.")
		}
		synctest.Sleep(quiet - time.Millisecond)
		if !live.alive(quiet) || live.quietCheckIn(quiet) != time.Second {
			t.Fatal("The final millisecond lost the minimum wait.")
		}
		synctest.Sleep(time.Millisecond)
		if live.alive(quiet) || live.quietCheckIn(quiet) != 0 {
			t.Fatal("The link stayed active at the quiet limit.")
		}
	})
}
