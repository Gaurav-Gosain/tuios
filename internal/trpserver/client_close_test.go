package trpserver_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

// TestCloseEndsAWaitingCall closes a client while a verb waits for its answer.
// The call must end at once and say that the connection is closed.
func TestCloseEndsAWaitingCall(t *testing.T) {
	r := newResumeRig(t, time.Minute)
	r.d.silent.Store(true)
	c := r.dial(t, trpclient.Options{})
	errc := make(chan error, 1)
	go func() {
		_, err := c.Call("list-sessions", nil)
		errc <- err
	}()
	select {
	case err := <-errc:
		t.Fatalf("the call ended before the close: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	_ = c.Close()
	select {
	case err := <-errc:
		if !errors.Is(err, trpclient.ErrClosed) {
			t.Fatalf("the call ended with %v, want %v", err, trpclient.ErrClosed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the call still waits 3 s after the client closed")
	}
}
