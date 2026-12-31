package trpclient

import (
	"bytes"
	"testing"

	"github.com/adrg/xdg"
	"tuios.dev/trp/transport"
)

func TestForgetAddressDropsOnlyItsTickets(t *testing.T) {
	old := xdg.StateHome
	xdg.StateHome = t.TempDir()
	t.Cleanup(func() { xdg.StateHome = old })
	for i, addr := range []string{"old:7878", "old:7878", "other:7878"} {
		n := transport.NodeID{byte(i + 1)}
		if err := SaveNode(KnownNode{Node: n, Addr: addr}); err != nil {
			t.Fatal(err)
		}
		if err := SaveTicket(n, []byte{byte(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ForgetNodesAt("old:7878"); err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]byte{nil, nil, {3}} {
		got, err := LookupTicket(transport.NodeID{byte(i + 1)})
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("Ticket %d is %v. Expected %v. Error %v", i+1, got, want, err)
		}
	}
}
