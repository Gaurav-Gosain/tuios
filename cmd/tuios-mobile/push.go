package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/internal/feedback"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/upush"
	"github.com/Gaurav-Gosain/tuios/internal/pushnotify"
)

type pushReg struct {
	Machine     string `json:"machine"`
	Token       string `json:"token"`
	Distributor string `json:"distributor"`
	Device      string `json:"device"`
	Endpoint    string `json:"endpoint,omitempty"`
	Registered  bool   `json:"registered,omitempty"`
	Error       string `json:"error,omitempty"`

	asked time.Time
}

type pushPayload struct {
	V         int      `json:"v"`
	Type      string   `json:"type"`
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Session   string   `json:"session"`
	Window    string   `json:"window"`
	Harness   string   `json:"harness"`
	Name      string   `json:"name"`
	Summary   string   `json:"summary"`
	Risk      []string `json:"risk"`
	RequestID string   `json:"request_id"`
	Options   []string `json:"options"`
	Machine   string   `json:"machine"`
	Host      string   `json:"host"`
	HeldEdit  bool     `json:"held_edit"`
	Truncated bool     `json:"truncated"`
	PromptID  string   `json:"prompt_id"`
	Actions   []string `json:"actions"`
	Choices   []struct {
		N     int    `json:"n"`
		Label string `json:"label"`
	} `json:"choices"`
	Question    string `json:"question"`
	PlanHead    string `json:"plan_head"`
	ContentFree bool   `json:"content_free"`
	Count       int    `json:"count"`
}

var pushKeys = mygo.Secrets.Service("tuios-push")

type pusher struct {
	b   *backend
	n   *notifier
	dir string
	on  func() bool

	busy   sync.Mutex
	kicked atomic.Int64
	mu     sync.Mutex
	regs   map[string]*pushReg
	dist   []upush.Distributor
	none   bool
}

func newPusher(b *backend, n *notifier, dir string, on func() bool) *pusher {
	p := &pusher{b: b, n: n, dir: dir, on: on, regs: map[string]*pushReg{}}
	var list []*pushReg
	if data, err := os.ReadFile(filepath.Join(dir, "push.json")); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	for _, r := range list {
		if r != nil && r.Token != "" {
			p.regs[r.Token] = r
		}
	}
	upush.Watch(upush.Handlers{
		Endpoint:     func(token, endpoint string) { go p.endpoint(token, endpoint) },
		Message:      p.message,
		Failed:       func(token, reason string) { p.failed(token, "The push app refused: "+reason) },
		Unregistered: func(token string) { p.failed(token, "The push app ended the registration.") },
	})
	return p
}

func (p *pusher) saveLocked() {
	list := make([]*pushReg, 0, len(p.regs))
	for _, r := range p.regs {
		list = append(list, r)
	}
	slices.SortFunc(list, func(a, b *pushReg) int { return strings.Compare(a.Machine, b.Machine) })
	data, _ := json.MarshalIndent(list, "", "  ")
	if err := os.WriteFile(filepath.Join(p.dir, "push.json"), data, 0o600); err != nil {
		log.Printf("push: save: %v", err)
	}
}

func (p *pusher) regOf(machine string) *pushReg {
	for _, r := range p.regs {
		if r.Machine == machine {
			return r
		}
	}
	return nil
}

func (p *pusher) kick() {
	now := time.Now().UnixNano()
	if last := p.kicked.Load(); now-last < int64(5*time.Second) || !p.kicked.CompareAndSwap(last, now) {
		return
	}
	go p.sync()
}

func (p *pusher) sync() {
	if !p.busy.TryLock() {
		return
	}
	defer p.busy.Unlock()
	p.syncLocked()
}

func (p *pusher) settingsChanged() {
	p.busy.Lock()
	defer p.busy.Unlock()
	p.syncLocked()
}

func (p *pusher) syncLocked() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snap := p.b.Snapshot()
	if !p.on() {
		p.mu.Lock()
		regs := make([]*pushReg, 0, len(p.regs))
		for _, r := range p.regs {
			regs = append(regs, r)
		}
		p.mu.Unlock()
		for _, r := range regs {
			p.drop(ctx, r)
		}
		return
	}
	p.mu.Lock()
	var gone []*pushReg
	for _, r := range p.regs {
		if !slices.ContainsFunc(snap.Machines, func(m phone.Machine) bool { return m.Name == r.Machine && !m.State.AgentsDisabled }) {
			gone = append(gone, r)
		}
	}
	p.mu.Unlock()
	for _, r := range gone {
		p.drop(ctx, r)
	}
	dist, err := upush.Distributors(ctx)
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			log.Printf("push: distributors: %v", err)
		}
		return
	}
	p.mu.Lock()
	p.dist, p.none = dist, len(dist) == 0
	p.mu.Unlock()
	if len(dist) == 0 {
		return
	}
	for _, m := range snap.Machines {
		if !m.State.Up || m.State.AgentsDisabled {
			continue
		}
		p.mu.Lock()
		r := p.regOf(m.Name)
		if r != nil && !slices.ContainsFunc(dist, func(d upush.Distributor) bool { return d.Package == r.Distributor }) {
			r.Endpoint, r.Registered, r.asked = "", false, time.Time{}
			r.Distributor = dist[0].Package
		}
		if r == nil {
			r = &pushReg{Machine: m.Name, Token: newToken(), Distributor: dist[0].Package}
			r.Device = p.deviceName(m.Name) + "-" + r.Token[:6]
			p.regs[r.Token] = r
			p.saveLocked()
		}
		reg := *r
		p.mu.Unlock()
		switch {
		case reg.Registered:
		case reg.Endpoint != "":
			p.register(r)
		case time.Since(reg.asked) > time.Minute:
			p.ask(ctx, r)
		}
	}
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (p *pusher) deviceName(machine string) string {
	if c, err := p.b.conn(machine); err == nil {
		if d := c.saved().Device; d != "" {
			return d
		}
	}
	return "phone"
}

func (p *pusher) key(token string) (*pushnotify.PhoneKey, error) {
	if data, err := pushKeys.Get(token); err == nil && len(data) > 0 {
		return pushnotify.ParsePhoneKey(data)
	}
	k, err := pushnotify.NewPhoneKey()
	if err != nil {
		return nil, err
	}
	if err := pushKeys.Set(token, k.Marshal()); err != nil {
		return nil, err
	}
	return k, nil
}

func (p *pusher) ask(ctx context.Context, r *pushReg) {
	p.mu.Lock()
	r.asked = time.Now()
	machine, dist, token := r.Machine, r.Distributor, r.Token
	p.mu.Unlock()
	rem, _, err := p.b.remoteSoon(machine)
	if err != nil {
		p.fail(r, err.Error())
		return
	}
	var out struct {
		VAPID string `json:"vapid_public_key"`
	}
	if err := rem.CallHuman("list-push", map[string]any{}, &out); err != nil {
		p.fail(r, err.Error())
		return
	}
	if err := upush.Register(ctx, dist, token, out.VAPID); err != nil {
		p.fail(r, err.Error())
	}
}

func (p *pusher) endpoint(token, endpoint string) {
	p.mu.Lock()
	r := p.regs[token]
	if r == nil {
		p.mu.Unlock()
		log.Printf("push: an endpoint for no registration of this app")
		return
	}
	if r.Endpoint != endpoint {
		r.Endpoint, r.Registered = endpoint, false
		p.saveLocked()
	}
	p.mu.Unlock()
	p.register(r)
}

func (p *pusher) register(r *pushReg) {
	if !p.on() {
		return
	}
	p.mu.Lock()
	reg := *r
	p.mu.Unlock()
	k, err := p.key(reg.Token)
	if err != nil {
		p.fail(r, "this phone's push key: "+err.Error())
		return
	}
	rem, model, err := p.b.remoteSoon(reg.Machine)
	if err != nil {
		p.fail(r, err.Error())
		return
	}
	if !p.on() || model != nil && model.AgentsDisabled() {
		return
	}
	params := func() map[string]any {
		return map[string]any{"endpoint": reg.Endpoint, "p256dh": k.P256dh(), "auth": k.Auth(), "device": reg.Device}
	}
	err = rem.CallHuman("register-push", params(), nil)
	if err != nil && strings.Contains(err.Error(), "registered") {
		_ = rem.CallHuman("remove-push", map[string]any{"device": reg.Device}, nil)
		err = rem.CallHuman("register-push", params(), nil)
	}
	if err != nil {
		p.fail(r, err.Error())
		return
	}
	log.Printf("push: registered with %s", reg.Machine)
	p.mu.Lock()
	r.Registered, r.Error = true, ""
	p.saveLocked()
	p.mu.Unlock()
	p.b.changed()
}

func (p *pusher) drop(ctx context.Context, r *pushReg) {
	p.mu.Lock()
	reg := *r
	p.mu.Unlock()
	if reg.Registered {
		if rem, _, err := p.b.remoteSoon(reg.Machine); err == nil {
			if err := rem.CallHuman("remove-push", map[string]any{"device": reg.Device}, nil); err != nil {
				log.Printf("push: remove from %s: %v", reg.Machine, err)
			}
		}
	}
	if reg.Distributor != "" {
		_ = upush.Unregister(ctx, reg.Distributor, reg.Token)
	}
	_ = pushKeys.Delete(reg.Token)
	p.mu.Lock()
	delete(p.regs, reg.Token)
	p.saveLocked()
	p.mu.Unlock()
	p.b.changed()
}

func (p *pusher) fail(r *pushReg, why string) {
	log.Printf("push: %s: %s", r.Machine, why)
	p.mu.Lock()
	r.Error = why
	p.saveLocked()
	p.mu.Unlock()
	p.b.changed()
}

func (p *pusher) failed(token, why string) {
	p.mu.Lock()
	r := p.regs[token]
	if r != nil {
		r.Endpoint, r.Registered = "", false
	}
	p.mu.Unlock()
	if r != nil {
		p.fail(r, why)
	}
}

func (p *pusher) message(token string, body []byte) {
	if !p.on() {
		return
	}
	p.mu.Lock()
	r := p.regs[token]
	var machine string
	if r != nil {
		machine = r.Machine
	}
	p.mu.Unlock()
	if r == nil {
		log.Printf("push: a push for no registration of this app")
		return
	}
	k, err := p.key(token)
	if err != nil {
		log.Printf("push: key: %v", err)
		return
	}
	plain, err := pushnotify.Decrypt(k, pushnotify.DecodeBody(body))
	if err != nil {
		log.Printf("push: from %s: %v", machine, err)
		return
	}
	var pl pushPayload
	if err := json.Unmarshal(plain, &pl); err != nil || pl.V != 1 {
		log.Printf("push: from %s: not a payload of version 1", machine)
		return
	}
	log.Printf("push: %s of item %s from %s", pl.Type, pl.ID, machine)
	p.n.fromPush(machine, pl)
}

func notificationProblem(r *pushReg) string {
	start := "Notifications from " + r.Machine + " could not start. "
	switch {
	case feedback.Older("", r.Error):
		return start + "Update tuios on " + r.Machine + " and try again."
	case strings.HasPrefix(r.Error, "The push app "):
		return start + "Open the push app and try again."
	case strings.HasPrefix(r.Error, "this phone's push key"):
		return start + "Unlock this device and try again."
	default:
		return start + "Check the connection and try again."
	}
}

func (p *pusher) Status() string {
	if !p.on() {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.none {
		return "Install a UnifiedPush app, such as ntfy. Then come back to this page."
	}
	var ok, errs []string
	for _, r := range p.regs {
		switch {
		case r.Error != "":
			errs = append(errs, notificationProblem(r))
		case r.Registered:
			ok = append(ok, r.Machine)
		}
	}
	slices.Sort(ok)
	slices.Sort(errs)
	var b strings.Builder
	if len(ok) > 0 {
		name := ""
		for _, d := range p.dist {
			if r := p.regOf(ok[0]); r != nil && d.Package == r.Distributor {
				name = d.Name
			}
		}
		fmt.Fprintf(&b, "Notifications come through %s from %s.", cmp.Or(name, "the push app"), strings.Join(ok, ", "))
	}
	for _, e := range errs {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(e)
	}
	if b.Len() == 0 {
		return "Connecting to the push app."
	}
	return b.String()
}
