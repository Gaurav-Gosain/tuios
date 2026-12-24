package transport

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestABusyListenerNamesTheRefusal fills the room a listener keeps for
// connections that are not admitted, and checks that the next dial says that
// the server closed it.
func TestABusyListenerNamesTheRefusal(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true, MaxPendingPerHost: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Shutdown() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d := &Dialer{Pin: id.Pin(), NoQUIC: true}
	first, err := d.Dial(ctx, l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.CloseWithError(0, "") }()
	second, err := d.Dial(ctx, l.Addr().String())
	if err == nil {
		_ = second.CloseWithError(0, "")
		t.Fatal("the listener took a connection over its limit")
	}
	if !errors.Is(err, ErrDialRefused) {
		t.Fatalf("the refused dial says %q", err)
	}
}
