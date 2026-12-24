// Package tailnet is a Tailscale node inside the app. It runs in user space
// (tsnet), so it needs no VPN permission and no Tailscale app, and works
// beside both. A Node is a dial.Tailnet: TRP over QUIC and SSH go through it
// to the machines of the person's tailnet.
//
// The package has no screen and knows no app framework. The app gives it a
// folder, a key from the system's key store, and the network interfaces of
// the device, which Android tells to Java code only.
//
// Build the app with the tags of tags.sh. They leave out the parts of
// Tailscale that a phone does not use, and the log upload with them.
package tailnet
