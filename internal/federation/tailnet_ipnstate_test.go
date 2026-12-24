package federation

import (
	"encoding/json"
	"net/netip"
	"testing"
)

// TestTailnetStatusReadsTheCommandOutput decodes a status as the tailscale
// command prints it, with the fields discovery reads and some it does not.
func TestTailnetStatusReadsTheCommandOutput(t *testing.T) {
	const out = `{
  "Version": "1.90.0",
  "BackendState": "Running",
  "Self": {"ID": "n1", "HostName": "laptop", "DNSName": "laptop.tail1.ts.net.", "OS": "macOS", "UserID": 42, "TailscaleIPs": ["100.64.0.1", "fd7a::1"], "Online": false},
  "Peer": {
    "nodekey:bb": {"HostName": "build", "DNSName": "build.tail1.ts.net.", "OS": "linux", "UserID": 42, "TailscaleIPs": ["fd7a::2", "100.64.0.2"], "Tags": ["tag:ci"], "Online": true},
    "nodekey:aa": {"HostName": "Pixel", "DNSName": "pixel.tail1.ts.net.", "OS": "android", "UserID": 7, "TailscaleIPs": ["100.64.0.3"], "Online": true, "ShareeNode": true}
  },
  "User": {"42": {"ID": 42, "LoginName": "me@example.com"}, "7": {"ID": 7, "LoginName": "friend@example.com"}}
}`
	var st tailnetStatus
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	got := tailnetMachinesFrom(&st, DefaultTailnetOptions())
	if len(got) != 3 {
		t.Fatalf("got %d machines, want 3: %+v", len(got), got)
	}
	byName := map[string]TailnetMachine{}
	for _, m := range got {
		byName[m.Name] = m
	}
	if m := byName["laptop"]; !m.Self || !m.Online || m.IP != "100.64.0.1" || m.User != "me@example.com" || m.DNSName != "laptop.tail1.ts.net" {
		t.Errorf("self = %+v", m)
	}
	if m := byName["build"]; m.IP != "100.64.0.2" || len(m.Tags) != 1 || m.Tags[0] != "tag:ci" || m.OS != "linux" {
		t.Errorf("build = %+v", m)
	}
	if m := byName["pixel"]; !m.Shared || m.User != "friend@example.com" || m.Offered {
		t.Errorf("pixel = %+v", m)
	}
}

// TestRouteComesOnlyFromWhatTailscaleSays: a peer that is not active, a
// machine with one address off the tailnet and two peers with different paths
// have no route. A relay is named only for an active peer with no address.
func TestRouteComesOnlyFromWhatTailscaleSays(t *testing.T) {
	for _, c := range []struct {
		name string
		peer tailnetPeer
		via  string
	}{
		{"idle", tailnetPeer{Relay: "fra"}, ""},
		{"nothing", tailnetPeer{Active: true}, ""},
		{"direct", tailnetPeer{Active: true, Relay: "fra", CurAddr: "198.51.100.7:41641"}, RouteDirect},
		{"peer relay", tailnetPeer{Active: true, Relay: "fra", PeerRelay: "198.51.100.8:7777:vni:1"}, RoutePeerRelay},
		{"relay", tailnetPeer{Active: true, Relay: "fra"}, RouteRelay},
	} {
		if r, ok := c.peer.route(); r.Via != c.via || ok != (c.via != "") {
			t.Errorf("%s: route = %+v %v, want %q", c.name, r, ok, c.via)
		}
	}
	a, b, lan := netip.MustParseAddr("100.64.0.2"), netip.MustParseAddr("100.64.0.3"), netip.MustParseAddr("192.168.1.9")
	peers := map[netip.Addr]Route{a: {Via: RouteRelay, Relay: "fra"}, b: {Via: RouteDirect, Addr: "198.51.100.7:41641"}}
	if r := routeTo(peers, []netip.Addr{a}); !r.Relayed() {
		t.Errorf("one relayed address: route = %+v, want a relay", r)
	}
	for _, addrs := range [][]netip.Addr{nil, {lan}, {a, lan}, {a, b}} {
		if r := routeTo(peers, addrs); r != nil {
			t.Errorf("addresses %v: route = %+v, want none", addrs, r)
		}
	}
	if allOnTailnet([]netip.Addr{a, lan}) {
		t.Error("a machine with a LAN address counts as reached on its Tailscale address")
	}
}
