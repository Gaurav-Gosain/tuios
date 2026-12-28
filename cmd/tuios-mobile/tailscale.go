package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"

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
	b.mu.Lock()
	signs := b.signs
	b.mu.Unlock()
	if signs != nil {
		signs.follow()
	}
	b.changed()
}

func (b *backend) tailnetAdvice(m saved) (words string, signIn bool) {
	if b.node == nil || !slices.ContainsFunc(append(m.sshAddrs(), m.TRPAddr), dial.OnTailnet) {
		return "", false
	}
	switch st := b.node.Status(); {
	case st.Expired:
		return "The Tailscale sign-in of this device ended. Sign in again.", true
	case st.Phase == tailnet.Off, st.Phase == tailnet.SignIn:
		return "Sign in with Tailscale here, turn on the Tailscale app, or join the same Wi-Fi network as " + m.Name + ".", true
	case st.Phase == tailnet.Approval:
		return "An admin of your Tailscale must approve this device.", false
	case st.Phase == tailnet.On:
		return "Check that " + m.Name + " is on, and that Tailscale runs there.", false
	}
	return "", false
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

const serverPort = 7878

const (
	wayDirect  = "direct"
	wayTailnet = "through Tailscale"
	wayRelayed = "relayed"
)

func (b *backend) way(t dc.Transport) (way string, inside bool) {
	l, ok := t.(interface {
		Addr() string
		Inside() bool
	})
	if !ok || l.Addr() == "" {
		return "", false
	}
	addr := l.Addr()
	switch {
	case !dial.OnTailnet(addr):
		return wayDirect, false
	case l.Inside() && b.node != nil:
		if relayed, known := b.node.Relayed(addr); known && relayed {
			return wayRelayed, true
		}
		return wayTailnet, true
	}
	return wayTailnet, false
}

type tailscale struct {
	b     *backend
	open  func(url string) error
	mu    sync.Mutex
	asked bool
	since time.Time
	wants bool
	shown bool
}

func (b *backend) tailscale() phone.Tailnet {
	if b.node == nil {
		return nil
	}
	t := &tailscale{b: b, open: devnet.Open}
	b.mu.Lock()
	b.signs = t
	b.mu.Unlock()
	return t
}

func (t *tailscale) State() phone.TailnetState {
	st := t.b.node.Status()
	t.mu.Lock()
	asked, since := t.asked, t.since
	t.mu.Unlock()
	out := phone.TailnetState{Asked: asked, Since: since, Page: st.URL, Account: st.Account, Name: st.Name, Expires: st.Expires, Expired: st.Expired, Problem: st.Problem}
	switch st.Phase {
	case tailnet.Starting, tailnet.Asleep:
		out.Phase = phone.TailnetStarting
	case tailnet.SignIn:
		out.Phase = phone.TailnetSignIn
	case tailnet.Approval:
		out.Phase = phone.TailnetApproval
	case tailnet.On:
		out.Phase, out.Asked, out.Since = phone.TailnetOn, false, time.Time{}
	}
	return out
}

func (t *tailscale) SignIn() {
	t.mu.Lock()
	t.asked, t.wants, t.since = true, true, time.Now()
	t.mu.Unlock()
	t.b.changed()
	go func() {
		if err := t.b.node.SignIn(); err != nil {
			log.Printf("tailnet: sign in: %v", err)
		}
		t.follow()
	}()
}

func (t *tailscale) follow() {
	st := t.b.node.Status()
	t.mu.Lock()
	open := t.wants && st.Phase == tailnet.SignIn && st.URL != ""
	closes := t.shown && st.Phase != tailnet.SignIn
	if open {
		t.wants, t.shown = false, true
	}
	if closes {
		t.shown = false
	}
	if st.Phase == tailnet.On {
		t.asked, t.wants, t.since = false, false, time.Time{}
	}
	t.mu.Unlock()
	switch {
	case open:
		t.show(st.URL)
	case closes:
		if err := devnet.Back(); err != nil {
			log.Printf("tailnet: back to the app: %v", err)
		}
	}
}

func (t *tailscale) show(url string) {
	if err := t.open(url); err != nil {
		log.Printf("tailnet: open the page: %v", err)
	}
}

func (t *tailscale) ShowPage() {
	if url := t.b.node.Status().URL; url != "" {
		t.mu.Lock()
		t.shown = true
		t.mu.Unlock()
		go t.show(url)
	}
}

func (t *tailscale) Cancel() {
	t.mu.Lock()
	t.asked, t.wants, t.shown, t.since = false, false, false, time.Time{}
	t.mu.Unlock()
	go func() {
		t.b.node.Cancel()
		t.b.changed()
	}()
}

func (t *tailscale) SignOut(ctx context.Context) error { return t.b.node.SignOut(ctx) }

func (t *tailscale) Machines(ctx context.Context) ([]phone.TailnetMachine, error) {
	found, err := t.b.node.Machines(ctx, serverPort)
	if err != nil {
		return nil, err
	}
	t.b.mu.Lock()
	conns := append([]*conn(nil), t.b.conns...)
	t.b.mu.Unlock()
	known := map[string]string{}
	for _, c := range conns {
		m := c.saved()
		for _, a := range append(m.sshAddrs(), m.TRPAddr) {
			if host, _, err := net.SplitHostPort(a); err == nil {
				known[strings.ToLower(strings.TrimSuffix(host, "."))] = m.Name
			}
		}
	}
	out := make([]phone.TailnetMachine, 0, len(found))
	for _, m := range found {
		out = append(out, phone.TailnetMachine{Name: m.Name, Host: m.Host, Online: m.Online, Tuios: m.Tuios, Seen: m.Seen,
			Known: cmp.Or(known[strings.ToLower(m.Host)], known[strings.ToLower(m.Name)], known[m.Addr])})
	}
	return out, nil
}
