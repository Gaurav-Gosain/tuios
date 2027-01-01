//go:build !linux

// Package netwatch says when this machine gets a way out to other networks: at a
// wake from sleep, a change of Wi-Fi, a cable or a VPN.
package netwatch

import "context"

// Watch returns at once. Only Linux has a watcher.
func Watch(context.Context, func()) {}
