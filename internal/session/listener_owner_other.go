//go:build !linux

package session

import "net"

func claimListener(net.Listener) error { return nil }
