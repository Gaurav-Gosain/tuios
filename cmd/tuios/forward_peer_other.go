//go:build !linux

package main

import "net"

func forwardPeerIsUs(net.Conn) bool { return true }
