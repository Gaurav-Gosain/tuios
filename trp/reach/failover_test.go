package reach

import (
	"context"
	"testing"
	"time"

	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"
)

func TestPeerGoneOnOneRelayTriesTheOther(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	identity := func() *transport.Identity {
		id, err := transport.GenerateIdentity()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	server, client, id := identity(), identity(), identity()
	peer := NodeAddr{Node: server.Node()}
	var relays []Relay
	for range 2 {
		r := serveRelay(t, "127.0.0.1:0", "", id, peer.Node)
		relays = append(relays, Relay{URL: r.url, Pin: id.Pin()})
	}
	home, err := New(Config{Key: server.Key, Home: true, Relays: relays[1:]})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = home.Close() }()
	if err := home.WaitUp(ctx); err != nil {
		t.Fatal(err)
	}
	paths, err := New(Config{Key: client.Key, Relays: relays})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = paths.Close() }()
	for {
		ch := paths.Changed()
		paths.mu.Lock()
		ready := paths.links[0].c != nil && paths.links[1].c != nil
		paths.mu.Unlock()
		if ready {
			break
		}
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := paths.AddTicket(relay.IssueTicket(server.Key, client.Node(), time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	changed := paths.Changed()
	if _, err := paths.WriteTo([]byte("hello"), peer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if g, ok := paths.Gone(peer.Node); ok {
		t.Fatalf("The client abandons the dial after only one relay replies with %v.", g.Reason)
	}
	if _, err := paths.WriteTo([]byte("hello"), peer); err != nil {
		t.Fatal(err)
	}
	deadline, _ := ctx.Deadline()
	_ = home.SetReadDeadline(deadline)
	var buf [16]byte
	if n, _, err := home.ReadFrom(buf[:]); err != nil || string(buf[:n]) != "hello" {
		t.Fatalf("The server got %q on the second relay. Error %v", buf[:n], err)
	}
}
