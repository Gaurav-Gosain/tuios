package main

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

const signInKept = 10 * time.Minute

func (b *backend) tailnet() dial.Tailnet {
	if b.node == nil {
		return nil
	}
	return b.node
}

func (b *backend) tailnetChanged() {
	if b.node.On() {
		b.mu.Lock()
		conns := append([]*conn(nil), b.conns...)
		b.mu.Unlock()
		for _, c := range conns {
			if !c.linkUp() {
				poke(c.kick)
			}
		}
	}
	b.changed()
}

func (b *backend) restTailnet() {
	if b.node == nil {
		return
	}
	switch b.node.Status().Phase {
	case tailnet.SignIn, tailnet.Approval:
		time.AfterFunc(signInKept, func() {
			b.mu.Lock()
			away := b.away
			b.mu.Unlock()
			if away {
				b.node.Cancel()
				b.node.Sleep()
			}
		})
	default:
		b.node.Sleep()
	}
}

const (
	wayDirect  = "Direct"
	wayTailnet = "Over Tailscale"
	wayRelayed = "Relayed by Tailscale"
)

func (b *backend) way(t dc.Transport) string {
	l, ok := t.(interface {
		Addr() string
		Inside() bool
	})
	if !ok || l.Addr() == "" {
		return ""
	}
	addr := l.Addr()
	switch {
	case !dial.OnTailnet(addr):
		return wayDirect
	case l.Inside() && b.node != nil:
		if relayed, known := b.node.Relayed(addr); known && relayed {
			return wayRelayed
		}
	}
	return wayTailnet
}
