package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestHostedReportWaitsForReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h hostedCalls
		first := newHostedCallChannel(&captureConn{})
		next := newHostedCallChannel(&captureConn{})
		h.attach(first)
		h.detach(first)
		got := make(chan *hostedCallChannel, 1)
		go func() { got <- h.current(hostedCallsAttachWait) }()
		synctest.Wait()
		time.Sleep(hostedCallsRetry)
		h.attach(next)
		h.detach(first)
		if <-got != next || h.current(0) != next {
			t.Fatal("The report did not reach the new channel.")
		}
		h.detach(next)
		start := time.Now()
		if h.current(hostedCallsAttachWait) != nil || time.Since(start) != hostedCallsAttachWait {
			t.Fatal("A second disconnect did not get the full wait.")
		}
	})
}

func TestHostedReportStopsWaitingOnClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h hostedCalls
		got := make(chan *hostedCallChannel, 1)
		start := time.Now()
		go func() { got <- h.current(hostedCallsAttachWait) }()
		synctest.Wait()
		h.close()
		if <-got != nil || h.current(hostedCallsAttachWait) != nil || time.Since(start) != 0 {
			t.Fatal("The closed pane kept a report waiting.")
		}
	})
}

// TestAReportChannelOpensWhenTheLinkIsUp: the channel that carries the reports
// of a pane on another machine opens again when the link comes up, and not at
// the next look.
func TestAReportChannelOpensWhenTheLinkIsUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fed := &downFederation{}
		p := &remotePane{id: "12345678", host: "build", callsToken: "x", done: make(chan struct{}), fed: fed}
		s := &Session{ptys: map[string]*PTY{"p": {pty: p}}}
		d := &Daemon{ctx: t.Context()}
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			d.serveHostedCalls(s, "w", p)
		}()
		synctest.Wait()
		if got := fed.tries.Load(); got != 1 {
			t.Fatalf("%d tries at the start, want 1", got)
		}
		s.WakeWaitingPanes("other")
		synctest.Wait()
		if got := fed.tries.Load(); got != 1 {
			t.Fatalf("the link of another host made %d tries", got)
		}
		s.WakeWaitingPanes("build")
		synctest.Wait()
		if got := fed.tries.Load(); got != 2 {
			t.Fatalf("%d tries when the link came up, want 2", got)
		}
		close(p.done)
		<-ended
	})
}
