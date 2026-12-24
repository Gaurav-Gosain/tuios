//go:build js

package federation

import (
	"context"
	"net/netip"
)

// TailnetMachines reports no tailnet in the browser build: there is no
// tailscaled in a browser tab to ask.
func TailnetMachines(_ context.Context, _ TailnetOptions) ([]TailnetMachine, error) {
	return nil, ErrNoTailnet
}

func tailnetRoutes(context.Context, string) (map[netip.Addr]Route, error) { return nil, ErrNoTailnet }

func tailnetPing(context.Context, string, netip.Addr) {}

func tailnetNetCheck(context.Context, string) *NetCheck { return nil }
