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
