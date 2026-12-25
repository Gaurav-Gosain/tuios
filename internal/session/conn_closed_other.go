//go:build windows || js

package session

import "net"

func watchPeerClose(net.Conn) (<-chan struct{}, func()) { return nil, func() {} }
