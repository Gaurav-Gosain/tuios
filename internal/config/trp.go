package config

// TRPConfig is the [trp] table: settings of TRP, the tuios remote protocol.
// TRP is experimental.
type TRPConfig struct {
	// Reach is the [trp.reach] table: how a server and a client reach each
	// other through relays.
	Reach TRPReachConfig `toml:"reach,omitzero"`
}

// TRPReachConfig is the [trp.reach] table.
type TRPReachConfig struct {
	// Relays are the relays that tuios server homes on, at most 3. A client
	// takes the pin of a relay from this list.
	Relays []TRPRelay `toml:"relays,omitempty"`
}

// TRPRelay is one relay of [trp.reach].
type TRPRelay struct {
	// URL is the relay URL, https://HOST[:PORT]/tuios/relay.
	URL string `toml:"url"`
	// Pin is the pin of a relay with a self-signed key, as tuios relay
	// prints it. Empty checks the relay key with the system roots.
	Pin string `toml:"pin,omitempty"`
}
