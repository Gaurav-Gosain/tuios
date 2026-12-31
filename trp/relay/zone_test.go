package relay

import "testing"

func TestRelayURLWithIPv6Zone(t *testing.T) {
	const raw = "https://[fe80::1%25en0]:8443/relay"
	norm, err := NormalizeURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	again, err := NormalizeURL(norm)
	if err != nil || again != raw {
		t.Fatalf("The relay cannot use %q again. Got %q, %v", norm, again, err)
	}
}
