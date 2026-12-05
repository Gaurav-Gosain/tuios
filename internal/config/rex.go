package config

// RexConfig is the [rex] section. The daemon reads it: with Bridge on, it
// holds a control connection to a Rex server and keeps the Rex blocks that
// show tuios panes in step with the panes.
type RexConfig struct {
	// Bridge turns the Rex bridge on (default: false).
	Bridge bool `toml:"bridge"`
	// Server is the Rex server the bridge talks to: "local" or empty for
	// this machine's server, unix:///path, http://host:port or host[:port].
	Server string `toml:"server"`
}
