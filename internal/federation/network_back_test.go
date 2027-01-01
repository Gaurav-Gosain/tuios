package federation

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// TestALinkDialsWhenTheNetworkIsBack: a laptop that opens, or a Wi-Fi that
// comes back, gets its links at once and not at the end of a long backoff. Many
// route changes together cost one dial.
func TestALinkDialsWhenTheNetworkIsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		table, _ := NewTable([]Host{{Name: "box", Addr: "box"}})
		var dials atomic.Int32
		back := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		m := New(table, Options{
			Dial: func(context.Context, Host) (Transport, error) {
				dials.Add(1)
				return nil, errors.New("network is unreachable")
			},
			WatchNetwork: func(ctx context.Context, up func()) {
				for {
					select {
					case <-ctx.Done():
						return
					case <-back:
						up()
					}
				}
			},
		})
		m.Start(ctx)
		<-time.After(70 * time.Second)
		synctest.Wait()
		n := dials.Load()
		for range 5 {
			back <- struct{}{}
		}
		<-time.After(networkSettle)
		synctest.Wait()
		if got := dials.Load() - n; got != 1 {
			t.Fatalf("%d dials when the network came back, want 1", got)
		}
		<-time.After(2 * time.Second)
		synctest.Wait()
		if got := dials.Load() - n; got != 2 {
			t.Fatalf("%d dials in the 2 seconds after that, want 2: the backoff did not start again", got)
		}
		cancel()
		m.Stop()
	})
}

// TestANetworkThatIsBackChecksAnOpenLink: a link that was up asks its host at
// once. A link that waits for a sign-in is left alone.
func TestANetworkThatIsBackChecksAnOpenLink(t *testing.T) {
	l := newLink(Host{Name: "far"}, Options{}.withDefaults())
	l.set(StatusUp, "", "")
	l.networkBack()
	if len(l.probe) != 1 || !l.retryProbe || len(l.wake) != 0 {
		t.Fatal("the open link was not checked")
	}
	l = newLink(Host{Name: "far"}, Options{}.withDefaults())
	l.set(StatusApproval, "", "")
	l.networkBack()
	if len(l.probe) != 0 || len(l.wake) != 0 || l.asked {
		t.Fatal("a link that waits for a sign-in was dialed")
	}
}
