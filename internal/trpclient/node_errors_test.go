package trpclient

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/transport"
)

func TestNodeOnlyDialErrors(t *testing.T) {
	n := transport.NodeID{1}
	for _, reason := range []error{transport.ErrDialRefused, transport.ErrPinMismatch} {
		ctx, cancel := context.WithCancel(t.Context())
		opts := Options{Node: n, Pin: n.Pin(), Signers: []ssh.Signer{}, Dial: func(context.Context, bool) (transport.Conn, error) {
			cancel()
			return nil, reason
		}}
		_, err := Dial(ctx, opts)
		cancel()
		if err == nil || !strings.Contains(err.Error(), n.String()) || strings.Contains(err.Error(), "--forget "+n.String()) {
			t.Errorf("The error must identify the node and avoid a bare node ID after --forget. Got %v", err)
		}
	}
}
