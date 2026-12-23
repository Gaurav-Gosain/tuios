//go:build !linux

package x11fwd

import "net"

func deferSilent(net.Listener, int) {}
