package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"tuios.dev/trp/transport"
)

type saved struct {
	Name    string `json:"name"`
	Addr    string `json:"addr"`
	User    string `json:"user,omitempty"`
	Command string `json:"command,omitempty"`
	Device  string `json:"device,omitempty"`
	HostKey string `json:"host_key,omitempty"`
	TRPAddr string `json:"trp_addr,omitempty"`
	TRPPin  string `json:"trp_pin,omitempty"`
}

type backend struct {
	dir     string
	signer  ssh.Signer
	pub     string
	changed func()

	mu    sync.Mutex
	conns []*conn
	facts phone.Snapshot

	away   bool
	paused bool
	pauseT *time.Timer
	panes  map[*livePane]struct{}

	layouts sync.Map
}

func newBackend(dir string, changed func()) (*backend, error) {
	signer, pub, err := dial.LoadKey(dir, "tuios-mobile")
	if err != nil {
		return nil, fmt.Errorf("this phone's key: %w", err)
	}
	b := &backend{dir: dir, signer: signer, pub: strings.TrimSpace(pub), changed: changed}
	var list []saved
	if data, err := os.ReadFile(filepath.Join(dir, "machines.json")); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	for _, m := range list {
		b.conns = append(b.conns, b.start(m))
	}
	return b, nil
}

func (b *backend) save() {
	b.mu.Lock()
	list := make([]saved, 0, len(b.conns))
	for _, c := range b.conns {
		list = append(list, c.saved())
	}
	b.mu.Unlock()
	data, _ := json.MarshalIndent(list, "", "  ")
	if err := os.WriteFile(filepath.Join(b.dir, "machines.json"), data, 0o600); err != nil {
		log.Printf("save machines: %v", err)
	}
}

func (b *backend) setFacts(fn func(s *phone.Snapshot)) {
	b.mu.Lock()
	fn(&b.facts)
	b.mu.Unlock()
	b.changed()
}

func (b *backend) Snapshot() phone.Snapshot {
	b.mu.Lock()
	snap := b.facts
	conns := slices.Clone(b.conns)
	b.mu.Unlock()
	snap.Machines = nil
	for _, c := range conns {
		snap.Machines = append(snap.Machines, c.machine())
	}
	return snap
}

func (b *backend) conn(name string) (*conn, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		if c.name() == name {
			return c, nil
		}
	}
	return nil, fmt.Errorf("%s is not paired", name)
}

func (b *backend) remote(name string) (*dc.Remote, *appui.Model, error) {
	c, err := b.conn(name)
	if err != nil {
		return nil, nil, err
	}
	r, m := c.live()
	if r == nil {
		return nil, nil, fmt.Errorf("%s is not connected", name)
	}
	return r, m, nil
}

const linkWait = 10 * time.Second

func (b *backend) remoteSoon(name string) (*dc.Remote, *appui.Model, error) {
	b.wake()
	end := time.Now().Add(linkWait)
	for {
		r, m, err := b.remote(name)
		if err == nil || time.Now().After(end) {
			return r, m, err
		}
		if _, cerr := b.conn(name); cerr != nil {
			return nil, nil, cerr
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (b *backend) Approve(machine string, it dc.AttentionItem, always bool) error {
	_, m, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return m.Approve(it, always)
}

func (b *backend) Deny(machine string, it dc.AttentionItem, message string) error {
	_, m, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return m.Deny(it, message)
}

func (b *backend) Mark(machine string, params map[string]any) (string, error) {
	_, m, err := b.remoteSoon(machine)
	if err != nil {
		return "", err
	}
	return m.Mark(params)
}

func (b *backend) Dismiss(machine, id string) error {
	_, m, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return m.Dismiss(id)
}

func (b *backend) Reply(machine string, ag dc.Agent, text string) error {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	if p, err := r.Peek(ag.Session, ag.Window); err == nil && p.Found && slices.Contains(p.Actions, "text") {
		_, err = r.Respond(ag.Session, ag.Window, "text", text, p.PromptID)
		return err
	}
	return r.Call("send-agent-message", map[string]any{"session": ag.Session, "to": ag.Window, "text": text}, nil)
}

func (b *backend) Queue(machine string, ag dc.Agent, text string) (string, error) {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return "", err
	}
	if p, err := r.Peek(ag.Session, ag.Window); err == nil && p.Found && slices.Contains(p.Actions, "text") {
		_, err = r.Respond(ag.Session, ag.Window, "text", text, p.PromptID)
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	err = r.CallHuman("queue-prompt", map[string]any{"session": ag.Session, "window": ag.Window, "text": text,
		"client_id": fmt.Sprintf("phone-%d", time.Now().UnixNano())}, &out)
	return out.ID, err
}

func (b *backend) Queued(machine, session, window string) ([]phone.Queued, error) {
	r, _, err := b.remote(machine)
	if err != nil {
		return nil, err
	}
	var out struct {
		Entries []phone.Queued `json:"entries"`
	}
	err = r.Call("list-queued", map[string]any{"session": session, "window": window}, &out)
	return out.Entries, err
}

func (b *backend) Unqueue(machine, session, window, id, text string, now bool) error {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	if err := r.CallHuman("cancel-queued", map[string]any{"session": session, "window": window, "id": id}, nil); err != nil {
		return err
	}
	if !now {
		return nil
	}
	return r.Call("send-text", map[string]any{"session": session, "window": window, "text": text, "submit": true}, nil)
}

func (b *backend) Transcript(machine, session, window, after, before string) (appui.Page, error) {
	_, m, err := b.remoteSoon(machine)
	if err != nil {
		return appui.Page{}, err
	}
	return m.Transcript(session, window, after, before)
}

func (b *backend) Thread(machine, session string) ([]dc.Message, error) {
	_, m, err := b.remote(machine)
	if err != nil {
		return nil, err
	}
	return m.Thread(session, 0)
}

func (b *backend) Call(machine, verb string, params map[string]any, out any) error {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return r.Call(verb, params, out)
}

func (b *backend) Windows(machine, session string) ([]dc.WindowRow, error) {
	r, _, err := b.remote(machine)
	if err != nil {
		return nil, err
	}
	return r.Windows(session)
}

type rawLayout struct {
	workspace int
	tree      map[string]any
	leaves    map[string]any
	nodes     map[*phone.Tree]map[string]any
}

func (b *backend) Layout(machine, session string) (*phone.Tree, error) {
	r, _, err := b.remote(machine)
	if err != nil {
		return nil, err
	}
	var out struct {
		Workspace int            `json:"workspace"`
		Tree      map[string]any `json:"tree"`
		Leaves    map[string]any `json:"leaves"`
		Tiling    bool           `json:"tiling"`
	}
	if err := r.Call("layout-tree", map[string]any{"session": session}, &out); err != nil {
		return nil, err
	}
	root, _ := out.Tree["root"].(map[string]any)
	if root == nil {
		return nil, nil
	}
	raw := &rawLayout{workspace: out.Workspace, tree: out.Tree, leaves: out.Leaves, nodes: map[*phone.Tree]map[string]any{}}
	t := raw.parse(root)
	b.layouts.Store(machine+"/"+session, raw)
	return t, nil
}

func (raw *rawLayout) parse(n map[string]any) *phone.Tree {
	if n == nil {
		return nil
	}
	l, _ := n["left"].(map[string]any)
	r, _ := n["right"].(map[string]any)
	t := &phone.Tree{}
	raw.nodes[t] = n
	if l == nil || r == nil {
		id, _ := n["window_id"].(float64)
		t.Pane, _ = raw.leaves[strconv.Itoa(int(id))].(string)
		return t
	}
	st, _ := n["split_type"].(float64)
	t.Row = int(st) == 1
	t.Ratio, _ = n["split_ratio"].(float64)
	t.A, t.B = raw.parse(l), raw.parse(r)
	return t
}

func (b *backend) SetLayout(machine, session string, t *phone.Tree) error {
	v, ok := b.layouts.Load(machine + "/" + session)
	if !ok {
		return errors.New("the layout is not loaded")
	}
	raw := v.(*rawLayout)
	var walk func(t *phone.Tree)
	walk = func(t *phone.Tree) {
		if t == nil {
			return
		}
		if n := raw.nodes[t]; n != nil && t.A != nil {
			n["split_ratio"] = t.Ratio
		}
		walk(t.A)
		walk(t.B)
	}
	walk(t)
	r, _, err := b.remote(machine)
	if err != nil {
		return err
	}
	return r.Call("set-layout-tree", map[string]any{"session": session, "workspace": raw.workspace, "tree": raw.tree, "leaves": raw.leaves}, nil)
}

func (b *backend) OpenPane(machine, session, window string, changed func()) phone.Pane {
	p := &livePane{changed: changed, kick: make(chan struct{}, 1), b: b}
	p.term = termview.New(80, 24, termview.Palette{}, nil)
	p.remote = func() (*dc.Remote, error) {
		r, _, err := b.remote(machine)
		return r, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	b.mu.Lock()
	if b.panes == nil {
		b.panes = map[*livePane]struct{}{}
	}
	b.panes[p] = struct{}{}
	b.mu.Unlock()
	go p.run(ctx, session, window)
	return p
}

func (b *backend) kickPanes() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for p := range b.panes {
		select {
		case p.kick <- struct{}{}:
		default:
		}
	}
}

func (b *backend) Pair(ctx context.Context, link string, progress func(string)) error {
	l, err := pairclient.Parse(link)
	if err != nil {
		return errors.New("This is not a code from tuios pair.")
	}
	progress("Check that the machine shows the code " + l.Check(b.pub) + ", then wait.")
	res, err := l.Pair(ctx, deviceName(), b.pub)
	if err != nil {
		return err
	}
	addr := ""
	if len(res.SSH) > 0 {
		addr = res.SSH[0]
	}
	if _, _, err := net.SplitHostPort(addr); err != nil && addr != "" {
		addr = net.JoinHostPort(addr, "22")
	}
	cmd, _, _ := strings.Cut(res.Command, " ")
	m := saved{Name: l.Machine, Addr: addr, User: res.User, Command: cmd, Device: res.Device, HostKey: res.HostKey}
	progress("Paired. Connecting to " + m.Name + ".")
	b.add(m)
	return nil
}

func deviceName() string {
	if v := os.Getenv("TUIOS_MOBILE_DEVICE"); v != "" {
		return v
	}
	return "phone"
}

func (b *backend) add(m saved) *conn {
	c := b.start(m)
	b.mu.Lock()
	b.conns = slices.DeleteFunc(b.conns, func(x *conn) bool {
		if x.name() == m.Name {
			x.stop()
			return true
		}
		return false
	})
	b.conns = append(b.conns, c)
	b.mu.Unlock()
	b.save()
	b.changed()
	return c
}

var errPinChanged = errors.New("This machine is in the list with a different pin. Remove the machine first if you trust the new pin.")

func (b *backend) keptPin(addr string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		if m := c.saved(); m.TRPAddr == addr && m.TRPPin != "" {
			return m.TRPPin
		}
	}
	return ""
}

var errNoPin = errors.New("Add the pin of the server to the address: tuios://host:port?pin=SHA256:... Run tuios server pin on the machine to see the pin.")

func (b *backend) Add(ctx context.Context, addr, user string) error {
	m := saved{Addr: addr, User: user, Device: deviceName()}
	if trpclient.IsURI(addr) {
		t, err := trpclient.ParseURI(addr)
		if err != nil {
			return err
		}
		if t.Pin.IsZero() {
			return errNoPin
		}
		m.Name, m.Addr, m.TRPAddr, m.TRPPin = t.Host, "tuios://"+t.Addr(), t.Addr(), t.Pin.String()
		if old := b.keptPin(m.TRPAddr); old != "" && old != m.TRPPin {
			return errPinChanged
		}
	} else {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = addr
			m.Addr = net.JoinHostPort(addr, "22")
		}
		m.Name = host
		if user == "" {
			return errors.New("Give the user on the machine.")
		}
	}
	c := b.add(m)
	for {
		if r, _ := c.live(); r != nil {
			return nil
		}
		if st := c.machine().Status; st.State == dc.TransportDown && st.Text != "" {
			return errors.New(st.Text)
		}
		select {
		case <-ctx.Done():
			return errors.New("The machine did not answer.")
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (b *backend) Forget(machine string) error {
	b.mu.Lock()
	b.conns = slices.DeleteFunc(b.conns, func(c *conn) bool {
		if c.name() == machine {
			c.stop()
			return true
		}
		return false
	})
	b.mu.Unlock()
	b.save()
	b.changed()
	return nil
}

func (b *backend) Refresh() {
	b.mu.Lock()
	conns := slices.Clone(b.conns)
	b.mu.Unlock()
	for _, c := range conns {
		if _, m := c.live(); m != nil {
			go func() { _ = m.Refresh() }()
		}
	}
}

func (b *backend) PublicKey() string { return b.pub }

func (b *backend) Do(machine, verb string, params map[string]any) (map[string]any, error) {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := r.Call(verb, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}

const pauseAfter = 10 * time.Second

func (b *backend) SetAway(away bool) {
	b.mu.Lock()
	b.away = away
	if b.pauseT != nil {
		b.pauseT.Stop()
		b.pauseT = nil
	}
	if away {
		b.pauseT = time.AfterFunc(pauseAfter, b.pause)
	}
	resumed := !away && b.resumeLocked()
	var retry []*conn
	if !away && !resumed {
		retry = slices.Clone(b.conns)
	}
	b.mu.Unlock()
	if away {
		log.Printf("the app is in the background")
		return
	}
	if resumed {
		log.Printf("links started again: the app is on the screen")
	} else {
		log.Printf("the app is on the screen: links checked")
	}
	for _, c := range retry {
		c.retry()
	}
	b.kickPanes()
	b.changed()
}

func (b *backend) wake() {
	b.mu.Lock()
	resumed := b.resumeLocked()
	if resumed && b.away {
		if b.pauseT != nil {
			b.pauseT.Stop()
		}
		b.pauseT = time.AfterFunc(linkWait+pauseAfter, b.pause)
	}
	b.mu.Unlock()
	if resumed {
		log.Printf("links started again for an answer")
		b.changed()
	}
}

func (b *backend) pause() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.away || b.paused {
		return
	}
	b.paused = true
	for _, c := range b.conns {
		c.stop()
	}
	log.Printf("links paused: the app is in the background")
}

func (b *backend) resumeLocked() bool {
	if !b.paused {
		return false
	}
	b.paused = false
	for i, c := range b.conns {
		b.conns[i] = b.start(c.saved())
	}
	return true
}

type conn struct {
	b      *backend
	cancel context.CancelFunc

	mu     sync.Mutex
	m      saved
	t      dc.Transport
	r      *dc.Remote
	model  *appui.Model
	via    string
	status dc.TransportStatus
}

func (b *backend) start(m saved) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &conn{b: b, m: m, cancel: cancel, status: dc.TransportStatus{Name: m.Name, State: dc.TransportConnecting, Text: "Connecting"}}
	go c.run(ctx)
	return c
}

func (c *conn) name() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m.Name
}

func (c *conn) saved() saved {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m
}

func (c *conn) live() (*dc.Remote, *appui.Model) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.r, c.model
}

func (c *conn) stop() {
	c.cancel()
	c.mu.Lock()
	t := c.t
	c.mu.Unlock()
	if t != nil {
		_ = t.Close()
	}
}

func (c *conn) retry() {
	c.mu.Lock()
	t := c.t
	c.mu.Unlock()
	if r, ok := t.(interface{ Retry() }); ok {
		r.Retry()
	}
}

func (c *conn) machine() phone.Machine {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := phone.Machine{Name: c.m.Name, Addr: c.m.Addr, Via: c.via, Status: c.status}
	if c.t != nil {
		m.Status = c.t.Status()
	}
	if c.model != nil {
		m.State = c.model.State()
		if !m.State.Up && m.Status.State == dc.TransportUp {
			m.Status.State = dc.TransportConnecting
		}
	}
	if m.Addr == "" {
		m.Addr = "tuios://" + c.m.TRPAddr
	}
	return m
}

func (c *conn) setStatus(st dc.TransportState, text, detail string) {
	c.mu.Lock()
	c.status = dc.TransportStatus{Name: c.m.Name, State: st, Text: text, Detail: detail}
	c.mu.Unlock()
	c.b.changed()
}

func (c *conn) run(ctx context.Context) {
	wait := time.Second
	for ctx.Err() == nil {
		t, via, err := c.dial(ctx)
		if err == nil {
			r := dc.NewRemote(t, appVersion)
			model := appui.NewModel(r, c.b.changed)
			if err = model.Refresh(); err == nil {
				c.mu.Lock()
				c.t, c.r, c.model, c.via = t, r, model, via
				c.mu.Unlock()
				c.b.changed()
				c.b.kickPanes()
				if via == "SSH" {
					go c.learnTRP(r)
				}
				model.Watch(ctx)
				return
			}
			detail := t.Status().Detail
			_ = t.Close()
			c.setStatus(dc.TransportDown, "Not connected: "+err.Error(), detail)
		} else {
			c.setStatus(dc.TransportDown, "Not connected: "+err.Error(), "")
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(wait*2, 30*time.Second)
	}
}

func (c *conn) dial(ctx context.Context) (dc.Transport, string, error) {
	m := c.saved()
	var trpErr error
	if m.TRPAddr != "" && m.TRPPin != "" {
		pin, err := transport.ParsePin(m.TRPPin)
		if err == nil {
			dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			cl, derr := trpclient.Dial(dctx, trpclient.Options{Addr: m.TRPAddr, Pin: pin, Signers: []ssh.Signer{c.b.signer}, Build: appVersion})
			cancel()
			if derr == nil {
				return cl, "tuios://", nil
			}
			trpErr = derr
			log.Printf("%s: tuios:// did not connect, so ssh: %v", m.Name, derr)
		}
	}
	if m.Addr == "" || trpclient.IsURI(m.Addr) {
		if trpErr == nil {
			trpErr = errors.New("the pin of the TRP server is not known. Remove this machine and add it again with ?pin= in the address")
		}
		return nil, "", trpErr
	}
	link, err := dial.NewSSHLink(dial.SSHConfig{
		Addr: m.Addr, User: m.User, Command: m.Command, Device: m.Device,
		Key: c.b.signer, HostKey: m.HostKey, KnownHostFile: filepath.Join(c.b.dir, "known_host-"+m.Name),
		ClientVersion: appVersion,
	})
	if err != nil {
		return nil, "", err
	}
	return link, "SSH", nil
}

func (c *conn) learnTRP(r *dc.Remote) {
	var out struct {
		Running bool   `json:"running"`
		Pin     string `json:"pin"`
		Port    int    `json:"port"`
	}
	if err := r.Call("trp-pin", nil, &out); err != nil || !out.Running || out.Pin == "" || out.Port == 0 {
		return
	}
	c.mu.Lock()
	host, _, err := net.SplitHostPort(c.m.Addr)
	if err != nil {
		c.mu.Unlock()
		return
	}
	addr := net.JoinHostPort(host, strconv.Itoa(out.Port))
	learnt := c.m.TRPAddr != addr || c.m.TRPPin != out.Pin
	c.m.TRPAddr, c.m.TRPPin = addr, out.Pin
	c.mu.Unlock()
	if learnt {
		log.Printf("%s: TRP server at %s", c.name(), addr)
		c.b.save()
	}
}

type livePane struct {
	term    *termview.Term
	changed func()
	cancel  context.CancelFunc
	b       *backend
	remote  func() (*dc.Remote, error)
	kick    chan struct{}

	mu        sync.Mutex
	ps        *dc.PaneStream
	err       string
	fit, sent [2]int
	fitTimer  *time.Timer
	held      []byte
	heldAt    time.Time
	input     [][]byte
	sending   bool
}

const (
	holdInput    = 10 * time.Second
	holdInputMax = 4 << 10
)

const fitSettle = 250 * time.Millisecond

const leaseRenew = 10 * time.Second

func (p *livePane) Fit(cols, rows int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fit == [2]int{cols, rows} {
		return
	}
	p.fit = [2]int{cols, rows}
	if p.fitTimer != nil {
		p.fitTimer.Stop()
	}
	p.fitTimer = time.AfterFunc(fitSettle, func() { p.sendFit(false) })
}

func (p *livePane) sendFit(renew bool) {
	p.mu.Lock()
	ps, fit := p.ps, p.fit
	if ps == nil || (!renew && fit == p.sent) || (renew && fit == [2]int{}) {
		p.mu.Unlock()
		return
	}
	p.sent = fit
	p.mu.Unlock()
	if err := ps.Lease(fit[0], fit[1]); err != nil {
		log.Printf("pane lease: %v", err)
	}
}

func (p *livePane) Term() *termview.Term { return p.term }

func (p *livePane) Err() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *livePane) Send(b []byte) {
	if len(b) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ps == nil {
		if len(p.held) == 0 {
			p.heldAt = time.Now()
		}
		if len(p.held)+len(b) <= holdInputMax {
			p.held = append(p.held, b...)
		}
		return
	}
	p.input = append(p.input, b)
	if !p.sending {
		p.sending = true
		go p.sendInput(p.ps)
	}
}

func (p *livePane) sendInput(ps *dc.PaneStream) {
	for {
		p.mu.Lock()
		if len(p.input) == 0 || p.ps != ps {
			p.input, p.sending = nil, false
			p.mu.Unlock()
			return
		}
		b := p.input[0]
		p.input = p.input[1:]
		p.mu.Unlock()
		_ = ps.Input(b)
	}
}

func (p *livePane) sendHeld(ps *dc.PaneStream) {
	p.mu.Lock()
	held, at := p.held, p.heldAt
	p.held = nil
	p.mu.Unlock()
	if len(held) == 0 {
		return
	}
	if time.Since(at) > holdInput {
		log.Printf("pane: %d bytes typed while it connected again are too old to send", len(held))
		return
	}
	_ = ps.Input(held)
}

func (p *livePane) Close() {
	if p.cancel != nil {
		p.cancel()
	}
	if p.b != nil {
		p.b.mu.Lock()
		delete(p.b.panes, p)
		p.b.mu.Unlock()
	}
	p.mu.Lock()
	ps := p.ps
	p.ps = nil
	if p.fitTimer != nil {
		p.fitTimer.Stop()
	}
	p.mu.Unlock()
	if ps != nil {
		_ = ps.Close()
	}
}

func (p *livePane) fail(msg string) {
	p.mu.Lock()
	p.err = msg
	p.mu.Unlock()
	p.changed()
}

func (p *livePane) run(ctx context.Context, session, window string) {
	wait := time.Second
	note := "Connecting."
	for ctx.Err() == nil {
		r, err := p.remote()
		if err == nil {
			var closed bool
			closed, err = p.stream(ctx, r, session, window)
			if closed || ctx.Err() != nil {
				return
			}
			if err == nil {
				wait = time.Second
				note = "Connecting again."
			}
		}
		p.fail(note)
		select {
		case <-ctx.Done():
			return
		case <-p.kick:
			wait = time.Second
		case <-time.After(wait):
			wait = min(wait*2, 10*time.Second)
		}
	}
}

func (p *livePane) stream(ctx context.Context, r *dc.Remote, session, window string) (closed bool, err error) {
	params := map[string]any{"session": session, "window": window, "yield": true}
	p.mu.Lock()
	fit := p.fit
	p.mu.Unlock()
	if fit[0] > 0 && fit[1] > 0 {
		params["lease_cols"], params["lease_rows"] = fit[0], fit[1]
	}
	ps, reply, err := r.OpenPane(ctx, params)
	if err != nil {
		return false, err
	}
	p.mu.Lock()
	p.ps, p.err, p.sent = ps, "", fit
	p.mu.Unlock()
	p.sendFit(false)
	p.sendHeld(ps)
	done := make(chan struct{})
	defer close(done)
	go func() {
		renew := time.NewTicker(leaseRenew)
		defer renew.Stop()
		for {
			select {
			case <-done:
				return
			case <-renew.C:
				p.sendFit(true)
			}
		}
	}()
	defer func() {
		p.mu.Lock()
		if p.ps == ps {
			p.ps = nil
		}
		p.mu.Unlock()
		_ = ps.Close()
	}()
	if reply.Cols > 0 && reply.Rows > 0 {
		p.term.Resize(reply.Cols, reply.Rows)
	}
	p.changed()
	for {
		kind, payload, err := ps.ReadFrame()
		if err != nil {
			return false, nil
		}
		if !p.term.Apply(kind, payload) {
			p.fail("The pane closed: " + p.term.Ended())
			return true, nil
		}
		p.changed()
	}
}
