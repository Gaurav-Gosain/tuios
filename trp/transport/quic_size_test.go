package transport

import "testing"

// The first QUIC packets must fit a 1280-byte path MTU with IPv6 and UDP
// headers, or a tunnel such as Tailscale drops them and QUIC never comes up.
func TestQUICInitialPacketFitsMinimumMTU(t *testing.T) {
	const mtu, headers = 1280, 40 + 8
	s := quicConfig().InitialPacketSize
	if s == 0 || int(s)+headers > mtu {
		t.Fatalf("InitialPacketSize = %d, want at most %d so it fits a %d-byte MTU", s, mtu-headers, mtu)
	}
}
