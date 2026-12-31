package federation

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestHostCancellationDoesNotWaitForBlockedFrame(t *testing.T) {
	local, remote := net.Pipe()
	m := newMux(local, nil, 1)
	defer m.Close()
	defer remote.Close()
	c := newCaller(newStream(m, 1))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	repaired := make(chan struct{})
	go func() { _, err := c.call(ctx, "hello", nil, func(error) { close(repaired) }); ended <- err }()
	var one [1]byte
	_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := remote.Read(one[:]); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
	case <-time.After(time.Second):
		t.Error("canceled call still waiting for host to read")
	}
	_ = m.Close()
	select {
	case <-repaired:
	case <-time.After(time.Second):
		t.Fatal("missing failure callback")
	}
}
