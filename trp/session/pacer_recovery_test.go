package session

import (
	"context"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

func TestPacerIdleRestart(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		st := transport.RTTStats{Min: 25 * ms, Latest: 25 * ms}
		p := NewPacer(func() transport.RTTStats { return st })
		p.rate, p.knee, p.start = 5e6, 5e6, false
		p.peak, p.best = p.rate, p.rate
		time.Sleep(2 * time.Second)
		if err := p.Wait(ctx, pacerPacket); err != nil {
			t.Fatal(err)
		}
		if p.start || p.rate != 5e6 || p.knee != 5e6 {
			t.Fatal("a short pause lost the rate")
		}

		time.Sleep(2 * time.Minute)
		st.Min, st.Latest = 250*ms, 250*ms
		if err := p.Wait(ctx, pacerPacket); err != nil {
			t.Fatal(err)
		}
		if !p.start || p.rate != pacerStartRate || p.knee+p.peak+p.best != 0 || p.base != st.Latest || p.low != st.Min {
			t.Fatalf("the next copy kept the old path: %+v", p.Stats())
		}
	})
}
