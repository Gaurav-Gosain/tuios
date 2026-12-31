package trpclient

import (
	"slices"
	"testing"

	"github.com/adrg/xdg"
	"tuios.dev/trp/transport"
)

func TestKeepRelayWithComma(t *testing.T) {
	old := xdg.StateHome
	xdg.StateHome = t.TempDir()
	t.Cleanup(func() { xdg.StateHome = old })
	urls := []string{"https://relay.example:443/blue,green", "https://relay.example:443/blue%2Cgreen"}
	c := &Client{node: transport.NodeID{1}, relays: urls}
	if err := c.Keep(""); err != nil {
		t.Fatal(err)
	}
	k, ok, err := LookupNode(c.Node())
	if err != nil || !ok || !slices.Equal(k.Relays, urls) {
		t.Fatalf("Saved relays %q. Expected %q. Error %v", k.Relays, urls, err)
	}
}
