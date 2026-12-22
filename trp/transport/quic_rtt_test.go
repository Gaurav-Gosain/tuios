package transport

import (
	"testing"
	"time"

	"github.com/quic-go/quic-go"
)

func TestQUICInitialRTT(t *testing.T) {
	const initial = 100 * time.Millisecond
	for _, sent := range []uint64{1, 10000} {
		// The connection keeps its packet counters when the path changes.
		s := quic.ConnectionStats{MinRTT: initial, LatestRTT: initial, SmoothedRTT: initial, PacketsSent: sent}
		if got := quicRTTStats(s); got != (RTTStats{Sent: sent}) {
			t.Errorf("unmeasured path after %d packets: %+v", sent, got)
		}
		s.MeanDeviation = initial / 2
		if got := quicRTTStats(s); got.Min != initial || got.Smoothed != initial || got.Latest != initial {
			t.Errorf("measured 100 ms after %d packets: %+v", sent, got)
		}
	}
}
