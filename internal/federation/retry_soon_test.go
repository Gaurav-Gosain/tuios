package federation

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRetryRightAfterATryIsKept: a Retry that comes less than retryMinGap
// after a failed dial makes the next dial at the end of that gap, and does not
// leave it to the backoff.
func TestRetryRightAfterATryIsKept(t *testing.T) {
	table, problems := NewTable([]Host{{Name: "box", Addr: "box"}})
	if len(problems) > 0 {
		t.Fatal(problems[0])
	}
	dials := make(chan time.Time, 8)
	m := New(table, Options{
		InitialBackoff: time.Minute,
		MaxBackoff:     time.Minute,
		Dial: func(context.Context, Host) (Transport, error) {
			dials <- time.Now()
			return nil, errors.New("no network")
		},
	})
	m.Start(t.Context())
	t.Cleanup(m.Stop)
	<-dials
	time.Sleep(100 * time.Millisecond)
	m.Retry("box")
	select {
	case <-dials:
	case <-time.After(retryMinGap + 2*time.Second):
		t.Fatal("the link did not dial again")
	}
}
