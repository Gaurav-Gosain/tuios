package main

import (
	"crypto/rand"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/devnet"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

var tailnetKeys = mygo.Secrets.Service("tuios-tailnet")

func tailnetKey() ([]byte, error) {
	key, err := tailnetKeys.Get("state")
	if !errors.Is(err, mygo.ErrSecretNotFound) {
		return key, err
	}
	key = make([]byte, 32)
	_, _ = rand.Read(key)
	return key, tailnetKeys.Set("state", key)
}

func newNode(dir string) *tailnet.Node {
	if devnet.Needed() {
		tailnet.UseInterfaces(devnet.Interfaces)
	}
	return tailnet.New(tailnet.Config{
		Dir: filepath.Join(dir, "tailnet"),
		Key: tailnetKey,
	})
}

func (b *backend) useNode() {
	if b.node == nil {
		return
	}
	b.node.Use(func() string { return "tuios-" + phone.DeviceName(b.DeviceName()) }, func() { go b.tailnetChanged() })
	b.node.Wake()
}

func (b *backend) watchRoute() {
	devnet.WatchRoute(func(name string) {
		log.Printf("the default route is %q", name)
		go b.node.NetworkChanged(name)
	})
}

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

func (b *backend) tailnetAdvice(m saved) string {
	if b.node == nil || !slices.ContainsFunc(append(m.sshAddrs(), m.TRPAddr), dial.OnTailnet) {
		return ""
	}
	switch st := b.node.Status(); {
	case st.Expired:
		return "The Tailscale sign-in of this device ended. Sign in again."
	case st.Phase == tailnet.Approval:
		return "An admin of the tailnet must approve this device."
	case st.Phase == tailnet.On:
		return "Check that " + m.Name + " is on, and that Tailscale runs there."
	}
	return ""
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
