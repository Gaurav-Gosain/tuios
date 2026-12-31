package reach

import (
	"context"
	"net"
	"testing"

	"tuios.dev/trp/transport"
)

func TestEquivalentRelayURLsDialOnce(t *testing.T) {
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	p, err := New(Config{Key: id.Key, Home: true, Dial: dial, Relays: []Relay{{URL: "https://Relay.example"}, {URL: "https://relay.example:443/tuios/relay"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if len(p.links) != 1 {
		t.Fatalf("The server starts %d connections for one relay.", len(p.links))
	}
}
