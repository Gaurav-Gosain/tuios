package transport

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestABusyListenerNamesTheRefusal: a dial that the listener refused until the
// context ended says that the server closed it.
func TestABusyListenerNamesTheRefusal(t *testing.T) {
	id, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen("127.0.0.1:0", id, ListenOptions{NoQUIC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Shutdown() }()
	l.gate.mu.Lock()
	l.gate.rate = 0
	l.gate.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	d := &Dialer{Pin: id.Pin(), NoQUIC: true}
	second, err := d.Dial(ctx, l.Addr().String())
	if err == nil {
		_ = second.CloseWithError(0, "")
		t.Fatal("the listener took a connection over its limit")
	}
	if !errors.Is(err, ErrDialRefused) {
		t.Fatalf("the refused dial says %q", err)
	}
}
