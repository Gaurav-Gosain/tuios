package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/internal/feedback"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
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

	Addrs []string `json:"addrs,omitempty"`
}

func (m saved) sshAddrs() []string {
	if trpclient.IsURI(m.Addr) {
		return nil
	}
	return dial.First(m.Addr, m.Addrs)
}

func (m saved) trpAddrs() []string {
	if m.TRPAddr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(m.TRPAddr)
	if err != nil {
		return []string{m.TRPAddr}
	}
	var out []string
	for _, a := range m.sshAddrs() {
		if host, _, err := net.SplitHostPort(a); err == nil {
			out = append(out, net.JoinHostPort(host, port))
		}
	}
	if len(out) == 0 || !slices.Contains(out, m.TRPAddr) {
		out = append(out, m.TRPAddr)
	}
	return out
}

func (m saved) used(addr string) saved {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return m
	}
	for _, a := range m.sshAddrs() {
		if h, _, err := net.SplitHostPort(a); err == nil && h == host {
			m.Addrs = dial.First(a, m.sshAddrs())
			m.Addr = a
			break
		}
	}
	return m
}

func (m saved) advice(f dial.Fault) string {
	switch f {
	case dial.FaultUnreachable:
		if slices.ContainsFunc(append(m.sshAddrs(), m.TRPAddr), dial.OnTailnet) {
			return "Turn on Tailscale on this device, or join the same Wi-Fi network as " + m.Name + "."
		}
		return "Join the same Wi-Fi network as " + m.Name + ". Check that " + m.Name + " is on."
	case dial.FaultRefused:
		return "A machine answers, but it takes no SSH connections. Turn on SSH (Remote Login on a Mac) on " + m.Name + "."
	case dial.FaultHostKey:
		return "Another machine answers at this address, or " + m.Name + " has a new host key. Join its network, or pair it again."
	case dial.FaultAuth:
		if m.HostKey == "" && m.TRPPin == "" {
			return m.Name + " does not know the key of this device. Run tuios pair there, or add the key by hand."
		}
		return m.Name + " does not accept the key of this device. Pair the machine again."
	case dial.FaultVersion:
		return m.Name + " runs a version of tuios that this app cannot use. Update tuios on " + m.Name + ", then update this app."
	case dial.FaultNoDaemon:
		return "tuios is not running on " + m.Name + ". Start tuios there."
	case dial.FaultNoProgram:
		return "tuios is not on " + m.Name + ". Install it there."
	case dial.FaultNoTuios:
		return m.Name + " answers, but its tuios does not take this device. Start tuios on " + m.Name + ". If this does not help, update tuios there."
	}
	return ""
}

type backend struct {
	onlyTerminals atomic.Bool
	dir           string
	signer        ssh.Signer
	pub           string
	changed       func()

	mu    sync.Mutex
	model string
	conns []*conn
	facts phone.Snapshot

	away     bool
	paused   bool
	hold     bool
	quiet    bool
	pauseSeq uint64
	pauseT   *time.Timer
	panes    map[*livePane]struct{}

	layouts sync.Map

	trpOff map[string]time.Time

	node  *tailnet.Node
	signs *tailscale
}

const trpAgain = 10 * time.Minute

func (b *backend) restTRP(m saved) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.trpOff == nil {
		b.trpOff = map[string]time.Time{}
	}
	b.trpOff[m.TRPPin] = time.Now().Add(trpAgain)
}

func (b *backend) tryTRP(m saved) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.trpOff, m.TRPPin)
}

func (b *backend) trpRests(m saved) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Now().Before(b.trpOff[m.TRPPin])
}

func newBackend(dir string, changed func()) (*backend, error) {
	return newBackendOn(dir, changed, nil)
}

func newBackendOn(dir string, changed func(), node *tailnet.Node) (*backend, error) {
	return backendWithSettings(dir, changed, node, loadSettings(dir))
}

func backendWithSettings(dir string, changed func(), node *tailnet.Node, set phone.Settings) (*backend, error) {
	signer, pub, err := dial.LoadKeyFrom(deviceKey(runtime.GOOS, dir, mygo.Secrets), "tuios-mobile")
	if err != nil {
		return nil, fmt.Errorf("this phone's key: %w", err)
	}
	b := &backend{dir: dir, signer: signer, pub: strings.TrimSpace(pub), changed: changed, node: node}
	b.onlyTerminals.Store(set.OnlyTerminals)
	b.useNode()
	var list []saved
	if data, err := os.ReadFile(filepath.Join(dir, "machines.json")); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	for _, m := range list {
		b.conns = append(b.conns, b.start(m))
	}
	return b, nil
}

func (b *backend) setOnlyTerminals(on bool) {
	if b.onlyTerminals.Swap(on) == on {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		if _, m := c.live(); m != nil {
			m.SetOnlyTerminals(on)
		}
	}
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

func (b *backend) remote(name string) (*dc.Remote, *appui.MobileModel, error) {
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

func (b *backend) remoteSoon(name string) (*dc.Remote, *appui.MobileModel, error) {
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

func (b *backend) Decide(machine string, it dc.AttentionItem, reply dc.ApprovalReply) error {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return r.Decide(it, reply)
}

func (b *backend) AnswerAsk(machine string, it dc.AttentionItem, answer string) error {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return r.AnswerAsk(it, answer)
}

func (b *backend) agentRemote(machine string) (*dc.Remote, *appui.MobileModel, error) {
	if b.onlyTerminals.Load() {
		return nil, nil, context.Canceled
	}
	r, m, err := b.remoteSoon(machine)
	if b.onlyTerminals.Load() || m != nil && m.AgentsDisabled() {
		return nil, nil, context.Canceled
	}
	return r, m, err
}

func (b *backend) Approval(machine, requestID string) (dc.Approval, error) {
	r, _, err := b.remote(machine)
	if err != nil {
		return dc.Approval{}, err
	}
	return r.Approval(requestID)
}

func (b *backend) Prompt(machine, session, window string) (dc.Prompt, error) {
	r, _, err := b.agentRemote(machine)
	if err != nil {
		return dc.Prompt{}, err
	}
	return r.Peek(session, window)
}

func (b *backend) Answer(machine, session, window string, answer dc.PromptAnswer) (dc.PromptResult, error) {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return dc.PromptResult{}, err
	}
	return r.Answer(session, window, answer)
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

func (b *backend) Mail(machine, session, window, text string) error {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return err
	}
	return r.Call("send-agent-message", map[string]any{"session": session, "to": window, "text": text}, nil)
}

func (b *backend) Queue(machine string, q dc.QueuedPrompt) (string, error) {
	r, _, err := b.remoteSoon(machine)
	if err != nil {
		return "", err
	}
	return r.QueuePrompt(q)
}

func (b *backend) Queued(t phone.Target) ([]phone.Queued, error) {
	r, _, err := b.remote(t.Machine)
	if err != nil {
		return nil, err
	}
	var out struct {
		Entries []phone.Queued `json:"entries"`
	}
	run, err := r.CallRun(t.Daemon, "list-queued", map[string]any{"session": t.Session, "window": t.Window}, &out)
	for i := range out.Entries {
		out.Entries[i].Daemon = run
	}
	return out.Entries, err
}

func (b *backend) Unqueue(t phone.Target, id string, x dc.Expect) error {
	r, _, err := b.remoteSoon(t.Machine)
	if err != nil {
		return err
	}
	p := x.On(map[string]any{"session": t.Session, "window": t.Window, "id": id})
	if x.NoQuestion {
		p["if_no_question"] = true
	}
	return r.CallHumanAs(t.Daemon, "cancel-queued", p, nil)
}

func (b *backend) SendNow(t phone.Target, text string, x dc.Expect) error {
	r, _, err := b.remoteSoon(t.Machine)
	if err != nil {
		return err
	}
	return r.CallAs(t.Daemon, "send-text", x.On(map[string]any{"session": t.Session, "window": t.Window, "text": text, "submit": true}), nil)
}

func (b *backend) Transcript(machine, session, window, after, before string) (appui.Page, error) {
	_, m, err := b.agentRemote(machine)
	if err != nil {
		return appui.Page{}, err
	}
	return m.Transcript(session, window, after, before)
}

func (b *backend) TranscriptImage(machine, session, window, id string) ([]byte, error) {
	_, m, err := b.agentRemote(machine)
	if err != nil {
		return nil, err
	}
	return m.TranscriptImage(session, window, id)
}

func (b *backend) Thread(machine, session string) ([]dc.Message, error) {
	_, m, err := b.remote(machine)
	if err != nil {
		return nil, err
	}
	return m.Thread(session, 0)
}

func (b *backend) Call(machine, verb string, params map[string]any, out any) error {
	connect := b.remoteSoon
	if verb == "capture-pane" {
		connect = b.remote
	}
	r, _, err := connect(machine)
	if err != nil {
		return err
	}
	if verb == "file-list" && r.Transport().Caps().Has(dc.CapHuman) {
		return r.CallHuman(verb, params, out)
	}
	return r.Call(verb, params, out)
}

func (b *backend) CallAs(t phone.Target, verb string, params map[string]any, out any) error {
	r, _, err := b.remoteSoon(t.Machine)
	if err != nil {
		return err
	}
	return r.CallAs(t.Daemon, verb, params, out)
}

func (b *backend) Conditions(t phone.Target) (bool, error) {
	r, _, err := b.remoteSoon(t.Machine)
	if err != nil {
		return false, err
	}
	return r.KnowsConditions(t.Daemon)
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
	p := &livePane{changed: changed, kick: make(chan struct{}, 1), b: b, fitted: make(chan struct{}), machine: machine, session: session, window: window}
	p.term = termview.New(80, 24, termview.Palette{}, changed)
	p.term.OnPalette(p.sendReport)
	p.remote = func() (*dc.Remote, error) {
		r, _, err := b.remote(machine)
		return r, err
	}
	p.may = func() error { return b.mayNotWrite(machine) }
	p.up = func() bool {
		c, err := b.conn(machine)
		p.mu.Lock()
		owner := p.owner
		p.mu.Unlock()
		return err == nil && c.linkUpFor(owner)
	}
	p.nudge = func() {
		if c, err := b.conn(machine); err == nil {
			c.nudge()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	b.mu.Lock()
	if b.panes == nil {
		b.panes = map[*livePane]struct{}{}
	}
	b.panes[p] = struct{}{}
	b.mu.Unlock()
	go p.run(ctx)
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

func (b *backend) Pair(ctx context.Context, link, name string, progress func(phone.PairStep)) (phone.Paired, error) {
	var none phone.Paired
	l, err := pairclient.Parse(link)
	switch {
	case errors.Is(err, pairclient.ErrVersion):
		return none, &phone.PairError{Text: "This code is from a newer tuios.", Next: "Update the app, then scan the code again."}
	case err != nil && pairclient.IsLink(link):
		return none, &phone.PairError{Fault: phone.PairNotACode, Text: "The link is not complete.", Next: "Copy all of the link that tuios pair shows."}
	case err != nil:
		return none, &phone.PairError{Fault: phone.PairNotACode, Text: "This is not a link from tuios pair.", Next: "Paste the link that starts with tuios://pair."}
	}
	if l.Machine == "" {
		l.Machine = "machine"
	}
	l.Tailnet = b.tailnet()
	progress(phone.PairStep{Machine: l.Machine, Check: l.Check(b.pub)})
	if name = phone.DeviceName(name); name == "" {
		name = b.DeviceName()
	}
	res, err := l.Pair(ctx, name, b.pub)
	if err != nil {
		return none, pairError(l, err)
	}
	var addrs []string
	for _, a := range res.SSH {
		if _, _, err := net.SplitHostPort(a); err != nil {
			a = net.JoinHostPort(a, "22")
		}
		addrs = append(addrs, a)
	}
	addrs = dial.First("", addrs)
	cmd, _, _ := strings.Cut(res.Command, " ")
	m := saved{Name: l.Machine, Addr: addrs[0], Addrs: addrs, User: res.User, Command: cmd, Device: res.Device, HostKey: res.HostKey}
	m, was := b.add(m)
	return phone.Paired{Name: m.Name, Was: was, Waits: res.Waits}, nil
}

func pairError(l pairclient.Link, err error) error {
	again := "Run tuios pair on " + l.Machine + " again, then use the new code."
	fault := func(f phone.PairFault, text, next string) error {
		return &phone.PairError{Fault: f, Text: text, Next: next, Machine: l.Machine}
	}
	if refused, ok := errors.AsType[*pairclient.Error](err); ok {
		switch {
		case refused.Status == http.StatusConflict && strings.HasPrefix(refused.Text, "The name "):
			return phone.ErrNameInUse
		case refused.Status == http.StatusConflict:
			return fault(phone.PairFailed, "The key of this device is on "+l.Machine+" already.",
				"Type the address of "+l.Machine+". Or remove the key from ~/.ssh/authorized_keys there, then run tuios pair again.")
		case refused.Status == http.StatusGone:
			return fault(phone.PairUsed, "This code does not work any more.", again)
		case refused.Status == http.StatusForbidden && strings.Contains(refused.Text, "did not accept"):
			return fault(phone.PairRejected, "This device was not accepted on "+l.Machine+".", again)
		}
		return fault(phone.PairFailed, "The machine did not accept the pairing request.", again)
	}
	log.Printf("pair: %v", err)
	m := saved{Name: l.Machine, Addrs: l.PairAddrs}
	switch f := dial.FaultOf(err); f {
	case dial.FaultUnreachable:
		return fault(phone.PairUnreachable, "The app cannot reach "+l.Machine+".", m.advice(f))
	case dial.FaultRefused:
		return fault(phone.PairUnreachable, l.Machine+" refused the connection.", "Check that tuios pair still runs on "+l.Machine+". Then try again.")
	case dial.FaultVersion:
		return fault(phone.PairFailed, "The app cannot use this version of tuios.", "Update tuios on "+l.Machine+". Then run tuios pair again.")
	}
	return fault(phone.PairFailed, "The app could not pair with "+l.Machine+".", again)
}

func (b *backend) DeviceName() string {
	if v := os.Getenv("TUIOS_MOBILE_DEVICE"); v != "" {
		return v
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := phone.DeviceName(b.model); n != "" {
		return n
	}
	return "phone"
}

func (b *backend) setModel(model string) {
	b.mu.Lock()
	b.model = model
	b.mu.Unlock()
}

func (b *backend) Retry(machine string) {
	c, err := b.conn(machine)
	if err != nil {
		return
	}
	c.mu.Lock()
	c.advice, c.fault = "", ""
	c.status = dc.TransportStatus{Name: c.m.Name, State: dc.TransportConnecting, Text: "Connecting"}
	c.mu.Unlock()
	c.retry()
	b.changed()
}

func (b *backend) networkChanged() {
	b.mu.Lock()
	conns := slices.Clone(b.conns)
	b.mu.Unlock()
	if b.node != nil {
		b.node.NetworkChanged("")
	}
	log.Printf("the network changed: links checked")
	for _, c := range conns {
		c.retry()
		c.check()
	}
	b.kickPanes()
}

func (b *backend) knownHost(name string) string {
	return filepath.Join(b.dir, "known_host-"+name)
}

func (b *backend) hostKey(m saved) string {
	if m.HostKey == "" {
		data, _ := os.ReadFile(b.knownHost(m.Name))
		m.HostKey = string(data)
	}
	return strings.TrimSpace(m.HostKey)
}

func (b *backend) sameMachine(x, m saved) bool {
	xk, mk := b.hostKey(x), b.hostKey(m)
	if xk != "" && mk != "" && xk == mk || x.TRPPin != "" && x.TRPPin == m.TRPPin {
		return true
	}
	shares := x.TRPAddr != "" && x.TRPAddr == m.TRPAddr || slices.ContainsFunc(m.sshAddrs(), func(a string) bool { return slices.Contains(x.sshAddrs(), a) })
	return x.Name == m.Name && shares
}

func (b *backend) add(m saved) (now saved, was string) {
	b.mu.Lock()
	taken := map[string]bool{}
	var old []*conn
	for _, c := range b.conns {
		if x := c.saved(); b.sameMachine(x, m) {
			old = append(old, c)
			if was == "" {
				was = x.Name
			}
			if m.TRPAddr == "" && b.hostKey(x) == b.hostKey(m) {
				m.TRPAddr, m.TRPPin = x.TRPAddr, x.TRPPin
			}
		} else {
			taken[x.Name] = true
		}
	}
	for base, n := m.Name, 2; taken[m.Name]; n++ {
		m.Name = base + "-" + strconv.Itoa(n)
	}
	for _, c := range old {
		c.stop()
		_ = os.Remove(b.knownHost(c.name()))
	}
	b.conns = slices.DeleteFunc(b.conns, func(c *conn) bool { return slices.Contains(old, c) })
	b.conns = append(b.conns, b.start(m))
	b.mu.Unlock()
	b.save()
	b.changed()
	return m, was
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

var errNoUser = errors.New("Give the user on the machine.")

var errNoPin = errors.New("Add the pin of the server to the address: tuios://host:port?pin=SHA256:... Run tuios server pin on the machine to see the pin.")

func (b *backend) Add(ctx context.Context, addr, user string) (string, error) {
	m := saved{Addr: addr, User: user, Device: b.DeviceName()}
	if trpclient.IsURI(addr) {
		t, err := trpclient.ParseURI(addr)
		if err != nil {
			return "", err
		}
		if t.Pin.IsZero() {
			return "", errNoPin
		}
		m.Name, m.Addr, m.TRPAddr, m.TRPPin = t.Host, "tuios://"+t.Addr(), t.Addr(), t.Pin.String()
		if old := b.keptPin(m.TRPAddr); old != "" && old != m.TRPPin {
			return "", errPinChanged
		}
	} else {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = strings.Trim(addr, "[]")
			m.Addr = net.JoinHostPort(host, "22")
		}
		m.Name = host
		if user == "" {
			return "", errNoUser
		}
		m.HostKey = b.keptHostKey(m.Addr)
	}
	pins, err := os.MkdirTemp(b.dir, "adding-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(pins) }()
	c := b.newConn(m)
	c.pins = filepath.Join(pins, "known_host")
	go c.run(c.ctx)
	defer c.stop()
	if err := c.waitUp(ctx); err != nil {
		return "", err
	}
	if m.HostKey == "" && m.TRPPin == "" {
		key, err := os.ReadFile(c.pins)
		if err != nil {
			return "", err
		}
		m.HostKey = strings.TrimSpace(string(key))
	}
	m = b.known(m)
	m, _ = b.add(m)
	return m.Name, nil
}

func (b *backend) known(m saved) saved {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		if x := c.saved(); b.sameMachine(x, m) {
			m.Name = x.Name
			if len(m.sshAddrs()) > 0 {
				m.Addrs = dial.First(m.Addr, x.sshAddrs())
			} else if len(x.sshAddrs()) > 0 {
				x.TRPAddr, x.TRPPin = m.TRPAddr, m.TRPPin
				return x
			}
			return m
		}
	}
	return m
}

func (b *backend) keptHostKey(addr string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		if m := c.saved(); slices.Contains(m.sshAddrs(), addr) {
			return b.hostKey(m)
		}
	}
	return ""
}

func (c *conn) waitUp(ctx context.Context) error {
	for {
		if r, _ := c.live(); r != nil {
			return nil
		}
		if m := c.machine(); m.Status.State == dc.TransportDown && m.Status.Text != "" {
			if m.Advice != "" {
				return errors.New(m.Status.Text + ". " + m.Advice)
			}
			return errors.New(m.Status.Text)
		}
		select {
		case <-ctx.Done():
			return errors.New("The machine did not answer. " + c.saved().advice(dial.FaultUnreachable))
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (b *backend) Forget(machine string) error {
	b.mu.Lock()
	b.conns = slices.DeleteFunc(b.conns, func(c *conn) bool {
		if c.name() == machine {
			c.stop()
			_ = os.Remove(b.knownHost(machine))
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
	if !away {
		b.quietLocked(false)
	}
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
		c.check()
	}
	b.usePanes()
	b.kickPanes()
	b.changed()
}

func (b *backend) Hold(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hold == on {
		return
	}
	b.hold = on
	if on || !b.away || b.paused {
		return
	}
	if b.pauseT != nil {
		b.pauseT.Stop()
	}
	b.pauseT = time.AfterFunc(pauseAfter, b.pause)
}

func (b *backend) held() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hold
}

func (b *backend) isQuiet() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.quiet
}

func (b *backend) quietLocked(on bool) {
	if b.quiet == on {
		return
	}
	b.quiet = on
	for _, c := range b.conns {
		if _, m := c.live(); m != nil {
			m.Narrow(on)
		}
		poke(c.moved)
	}
}

func (b *backend) usePanes() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for p := range b.panes {
		p.Used()
	}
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
	if !b.away || b.paused {
		b.mu.Unlock()
		return
	}
	hold := b.hold
	b.pauseSeq++
	b.paused = !hold
	b.quietLocked(hold)
	conns := slices.Clone(b.conns)
	var gone sync.WaitGroup
	var gave atomic.Bool
	for p := range b.panes {
		ps, held := p.restStream()
		if ps == nil {
			continue
		}
		gone.Go(func() {
			if held {
				if err := ps.Lease(0, 0); err != nil {
					log.Printf("pane lease: %v", err)
				}
				gave.Store(true)
			}
			if hold {
				p.closeStream(ps)
			}
		})
	}
	b.mu.Unlock()
	gone.Wait()
	if hold {
		log.Printf("panes closed: the app is in the background, and agents work")
		return
	}
	if gave.Load() {
		time.Sleep(sendTime(conns))
	}
	for _, c := range conns {
		c.stop()
	}
	b.restTailnet()
	log.Printf("links paused: the app is in the background")
}

func sendTime(conns []*conn) time.Duration {
	rtt := 0
	for _, c := range conns {
		c.mu.Lock()
		t := c.t
		c.mu.Unlock()
		if t != nil {
			rtt = max(rtt, t.Status().RTTMillis)
		}
	}
	return min(time.Duration(rtt)*time.Millisecond+100*time.Millisecond, 500*time.Millisecond)
}

func (b *backend) resumeLocked() bool {
	if !b.paused {
		return false
	}
	b.paused = false
	if b.node != nil {
		b.node.Wake()
	}
	for i, c := range b.conns {
		b.conns[i] = b.start(c.saved())
	}
	return true
}

type conn struct {
	b      *backend
	ctx    context.Context
	cancel context.CancelFunc
	pins   string
	kick   chan struct{}
	moved  chan struct{}

	mu     sync.Mutex
	m      saved
	t      dc.Transport
	r      *dc.Remote
	model  *appui.MobileModel
	via    string
	status dc.TransportStatus
	advice string
	fault  dial.Fault

	askMu    sync.Mutex
	rights   phone.Rights
	rightsAt time.Time

	checker  *dc.Remote
	checking bool
	mute     bool
	nudged   time.Time
	sawDown  bool
}

func (b *backend) start(m saved) *conn {
	c := b.newConn(m)
	go c.run(c.ctx)
	return c
}

func (b *backend) newConn(m saved) *conn {
	ctx, cancel := context.WithCancel(context.Background())
	return &conn{b: b, m: m, ctx: ctx, cancel: cancel, pins: b.knownHost(m.Name), kick: make(chan struct{}, 1), moved: make(chan struct{}, 1), status: dc.TransportStatus{Name: m.Name, State: dc.TransportConnecting, Text: "Connecting"}}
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

func (c *conn) live() (*dc.Remote, *appui.MobileModel) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.r, c.model
}

func (c *conn) linkUp() bool {
	return c.linkUpFor(nil)
}

func (c *conn) linkUpFor(owner *dc.Remote) bool {
	c.mu.Lock()
	t, mute, current := c.t, c.mute, c.r
	c.mu.Unlock()
	return (owner == nil || owner == current) && !mute && t != nil && t.Status().State == dc.TransportUp
}

const (
	answerWait = time.Second
	nudgeGap   = time.Second
)

func (c *conn) nudge() {
	c.mu.Lock()
	t, early := c.t, time.Since(c.nudged) < nudgeGap
	if !early {
		c.nudged = time.Now()
	}
	c.mu.Unlock()
	switch {
	case early:
	case t != nil && t.Status().State == dc.TransportUp:
		c.check()
	default:
		c.retry()
	}
}

func (c *conn) check() {
	c.mu.Lock()
	t := c.t
	if t == nil || c.checking {
		c.mu.Unlock()
		return
	}
	if c.checker == nil {
		c.checker = dc.NewRemote(t, appVersion)
	}
	c.checking = true
	r := c.checker
	c.mu.Unlock()
	go c.awaitAnswer(t, r)
}

func (c *conn) awaitAnswer(t dc.Transport, r *dc.Remote) {
	answered := make(chan struct{})
	go func() {
		_ = r.Call("trp-pin", nil, nil)
		close(answered)
	}()
	select {
	case <-answered:
		c.checked(t, false)
		return
	case <-time.After(answerWait):
	}
	if t.Status().State == dc.TransportUp {
		if !c.checked(t, true) {
			return
		}
		log.Printf("%s: no answer in %v, so the link connects again", c.name(), answerWait)
		retryTransport(t)
	}
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	for t.Status().State == dc.TransportUp {
		select {
		case <-c.ctx.Done():
			return
		case <-answered:
			c.checked(t, false)
			return
		case <-look.C:
		}
	}
	c.checked(t, false)
}

func (c *conn) checked(t dc.Transport, mute bool) bool {
	c.mu.Lock()
	if c.t != t {
		c.mu.Unlock()
		return false
	}
	was := c.mute
	c.mute, c.checking = mute, mute
	if !mute && t.Status().State != dc.TransportUp {
		c.checker = nil
	}
	c.mu.Unlock()
	if was != mute {
		c.b.changed()
		if !mute {
			c.b.kickPanes()
		}
	}
	return true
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
	if t == nil {
		poke(c.kick)
		return
	}
	retryTransport(t)
}

func retryTransport(t dc.Transport) {
	switch t := t.(type) {
	case interface{ Retry() }:
		t.Retry()
	case interface{ Reconnect() }:
		t.Reconnect()
	}
}

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (c *conn) machine() phone.Machine {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, fault := phone.Machine{Name: c.m.Name, Addrs: c.m.sshAddrs(), Status: c.status, Advice: c.advice, Rights: c.rights}, c.fault
	if c.t != nil {
		m.Status, m.Advice, fault = c.t.Status(), "", ""
		c.sawDown = c.sawDown || m.Status.State != dc.TransportUp
		if l, ok := c.t.(interface{ Answered() time.Time }); ok {
			m.Seen = l.Answered()
		}
		if c.mute && m.Status.State == dc.TransportUp {
			m.Status.State = dc.TransportConnecting
		}
		if m.Status.State == dc.TransportConnecting {
			m.Status.Text = "Reconnecting"
		}
		if link, ok := c.t.(*dial.SSHLink); ok && m.Status.State == dc.TransportDown {
			fault = dial.FaultOf(link.Err())
			m.Advice = c.adviceOf(link.Err())
		}
		if m.Status.State == dc.TransportDown {
			if m.Advice == "" {
				switch {
				case m.Status.Text == string(federation.StatusNoDaemon):
					m.Advice = c.m.advice(dial.FaultNoDaemon)
				case feedback.Older("", m.Status.Text) || feedback.Older("", m.Status.Detail):
					m.Advice = feedback.Update
				default:
					m.Advice = feedback.Connection
				}
			}
			m.Status.Text = "Not connected"
		}
	}
	if c.model != nil {
		m.State = c.model.State()
		if m.State.Refreshed.After(m.Seen) {
			m.Seen = m.State.Refreshed
		}
		if !m.State.Up && m.Status.State == dc.TransportUp {
			m.Status.State, m.Status.Text = dc.TransportConnecting, "Reconnecting"
		}
	}
	if m.Status.State == dc.TransportDown {
		m.NoRoute, m.PairAgain = fault == dial.FaultUnreachable, fault == dial.FaultAuth || fault == dial.FaultHostKey
		if m.NoRoute {
			_, m.SignIn = c.b.tailnetAdvice(c.m)
		}
	}
	if len(m.Addrs) == 0 {
		m.Addrs = []string{"tuios://" + c.m.TRPAddr}
	}
	if m.Up() {
		m.Via, m.Addr = c.via, c.m.Addr
		m.Way, m.Inside = c.b.way(c.t)
		if c.via != "SSH" {
			m.Addr = c.m.TRPAddr
		}
	}
	return m
}

func (c *conn) adviceOf(err error) string {
	f := dial.FaultOf(err)
	if f == dial.FaultUnreachable {
		if s, _ := c.b.tailnetAdvice(c.m); s != "" {
			return s
		}
	}
	return c.m.advice(f)
}

func (c *conn) failed(err error, _ string) {
	c.mu.Lock()
	text := "Not connected"
	c.advice, c.fault = c.adviceOf(err), dial.FaultOf(err)
	if dc.VerbErrCode(err) != "" || feedback.Older("", err.Error()) {
		c.advice = phone.Refused(c.m.Name, "list", err)
	} else if c.advice == "" {
		c.advice = feedback.Connection
	}
	c.status = dc.TransportStatus{Name: c.m.Name, State: dc.TransportDown, Text: text}
	c.mu.Unlock()
	c.b.changed()
}

func (c *conn) drawnDown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	was := c.sawDown
	c.sawDown = false
	return was
}

func (c *conn) use(addr string) {
	if addr == "" {
		return
	}
	c.mu.Lock()
	old := c.m
	c.m = c.m.used(addr)
	if c.via != "SSH" {
		c.m.TRPAddr = addr
	}
	same := c.m.Addr == old.Addr && c.m.TRPAddr == old.TRPAddr
	name := c.m.Name
	c.mu.Unlock()
	if !same {
		log.Printf("%s: connected at %s", name, addr)
		c.b.save()
	}
}

type opened struct {
	t     dc.Transport
	r     *dc.Remote
	model *appui.MobileModel
	via   string
	addr  string

	rights phone.Rights
	rest   bool
}

func (c *conn) open(t dc.Transport, via, addr string) (o *opened, detail string, err error) {
	o = &opened{t: t, r: dc.NewRemote(t, appVersion), via: via, addr: addr}
	o.model = appui.NewMobileModel(o.r, func() {
		poke(c.moved)
		c.b.changed()
	})
	o.model.SetOnlyTerminals(c.b.onlyTerminals.Load())
	err = o.model.Refresh()
	link, overSSH := t.(*dial.SSHLink)
	if err == nil {
		if overSSH {
			o.addr = link.Addr()
		}
		o.rest = c.firstRights(o)
		return o, "", nil
	}
	detail = t.Status().Detail
	if overSSH && link.Err() != nil {
		err = link.Err()
	}
	_ = t.Close()
	return nil, detail, err
}

func (c *conn) adopt(ctx context.Context, o *opened) bool {
	c.mu.Lock()
	if ctx.Err() != nil {
		c.mu.Unlock()
		_ = o.t.Close()
		return false
	}
	if o.model != nil {
		o.model.SetOnlyTerminals(c.b.onlyTerminals.Load())
	}
	old := c.t
	c.t, c.r, c.model, c.via, c.advice = o.t, o.r, o.model, o.via, ""
	c.rights, c.rightsAt = o.rights, time.Now()
	c.checker, c.checking, c.mute = nil, false, false
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	c.use(o.addr)
	c.b.changed()
	c.b.kickPanes()
	if o.rest {
		go c.otherRights(o.r)
	}
	if o.via == "SSH" {
		go c.learnTRP(o.r)
	}
	return true
}

func (c *conn) run(ctx context.Context) {
	wait := time.Second
	for ctx.Err() == nil {
		o, detail, err := c.connect(ctx)
		if err == nil {
			for o != nil && c.adopt(ctx, o) {
				o = c.follow(ctx, o)
			}
			wait = time.Second
			continue
		}
		c.b.tryTRP(c.saved())
		c.failed(err, detail)
		if c.rest(ctx, wait) {
			wait = time.Second
		} else {
			wait = min(wait*2, pick(c.b.isQuiet(), quietRedial, redialMax))
		}
	}
}

const (
	redialMax   = 5 * time.Second
	quietRedial = time.Minute
	quietCheck  = 15 * time.Second
)

func pick(quiet bool, slow, fast time.Duration) time.Duration {
	if quiet {
		return slow
	}
	return fast
}

const (
	routeCheck  = 3 * time.Second
	followCheck = time.Second
	besideAfter = 3 * time.Second
	besideWait  = 20 * time.Second
	moveAfter   = 9 * time.Second

	trpBesideFirst = 3 * time.Second
	trpBesideMax   = 10 * time.Minute
)

func (c *conn) rest(ctx context.Context, wait time.Duration) (changed bool) {
	addrs := c.saved().sshAddrs()
	route := dial.Route(addrs)
	end := time.After(wait)
	tick := time.NewTicker(pick(c.b.isQuiet(), quietCheck, routeCheck))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-end:
			return false
		case <-c.kick:
			return true
		case <-tick.C:
			if dial.Route(addrs) != route {
				return true
			}
		}
	}
}

func (c *conn) follow(ctx context.Context, o *opened) (next *opened) {
	t := o.t
	wctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		o.model.Watch(wctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	link, _ := t.(interface{ Addr() string })
	addrs := c.saved().sshAddrs()
	check := time.NewTicker(followCheck)
	defer check.Stop()
	quiet := false
	var route string
	var down, routed time.Time
	var beside *besideSSH
	var trp *trpTry
	gap := trpBesideFirst
	again := time.Now().Add(gap)
	defer func() {
		if beside != nil {
			beside.drop()
		}
		if trp != nil {
			trp.drop()
		}
	}()
	for {
		if q := c.b.isQuiet(); q != quiet {
			quiet = q
			o.model.Narrow(q)
			if l, ok := t.(interface{ Rest(on bool) }); ok {
				l.Rest(q)
			}
			check.Reset(pick(q, quietCheck, followCheck))
		}
		var ssh <-chan *opened
		if beside != nil {
			ssh = beside.up
		}
		var better <-chan trpGot
		if trp != nil {
			better = trp.got
		}
		select {
		case <-ctx.Done():
			return nil
		case <-check.C:
		case <-c.moved:
		case r := <-better:
			trp = nil
			if r.o != nil {
				log.Printf("%s: moved from ssh to tuios://", c.name())
				return r.o
			}
			gap = min(2*gap, trpBesideMax)
			again = time.Now().Add(gap)
		case got := <-ssh:
			beside = nil
			if got != nil && t.Status().State != dc.TransportUp {
				log.Printf("%s: tuios:// is still away, so ssh", c.name())
				return got
			}
			if got != nil {
				_ = got.t.Close()
			}
			routed = time.Now()
		}
		if t.Status().State == dc.TransportUp {
			if beside != nil {
				beside.drop()
				beside = nil
			}
			stale := c.drawnDown()
			if !down.IsZero() {
				down = time.Time{}
				o.r.Redial()
				c.b.changed()
				c.b.kickPanes()
			} else if stale {
				c.b.changed()
			}
			if link != nil {
				c.use(link.Addr())
			}
			if m := c.saved(); o.via == "SSH" && trp == nil && time.Now().After(again) && c.mayTRP(m) {
				trp = c.tryTRP(ctx, m)
			}
			continue
		}
		now := time.Now()
		if down.IsZero() {
			down, routed, route = now, now, dial.Route(addrs)
			c.b.changed()
			if o.via == "SSH" {
				c.retry()
			}
		}
		if now.Sub(routed) >= routeCheck {
			routed = now
			if r := dial.Route(addrs); r != route {
				route = r
				c.retry()
			}
		}
		if o.via == "SSH" || beside != nil {
			continue
		}
		switch away := now.Sub(down); {
		case away >= moveAfter:
			c.mu.Lock()
			c.t, c.r = nil, nil
			c.status = dc.TransportStatus{Name: c.m.Name, State: dc.TransportConnecting, Text: "Reconnecting"}
			c.mu.Unlock()
			_ = t.Close()
			return nil
		case away >= besideAfter && len(addrs) > 0:
			beside = c.sshBeside(ctx)
		}
	}
}

type besideSSH struct {
	cancel context.CancelFunc
	up     chan *opened
}

func (s *besideSSH) drop() {
	s.cancel()
	go func() {
		if o := <-s.up; o != nil {
			_ = o.t.Close()
		}
	}()
}

func (c *conn) sshBeside(ctx context.Context) *besideSSH {
	ctx, cancel := context.WithTimeout(ctx, besideWait)
	s := &besideSSH{cancel: cancel, up: make(chan *opened, 1)}
	go func() {
		defer cancel()
		link, err := c.dialSSH(c.saved())
		if err != nil {
			s.up <- nil
			return
		}
		stop := context.AfterFunc(ctx, func() { _ = link.Close() })
		o, _, err := c.open(link, "SSH", "")
		if !stop() && o != nil {
			_ = link.Close()
			o = nil
		}
		if err != nil {
			log.Printf("%s: ssh beside tuios://: %v", c.name(), err)
		}
		s.up <- o
	}()
	return s
}

func (c *conn) dialSSH(m saved) (*dial.SSHLink, error) {
	return dial.NewSSHLink(dial.SSHConfig{
		Addr: m.Addr, Addrs: m.Addrs, Tailnet: c.b.tailnet(), User: m.User, Command: m.Command, Device: m.Device,
		Key: c.b.signer, HostKey: m.HostKey, KnownHostFile: c.pins,
		ClientVersion: appVersion,
	})
}

type trpTry struct {
	cancel context.CancelFunc
	got    chan trpGot
}

type trpGot struct {
	o      *opened
	detail string
	err    error
}

func (s *trpTry) drop() {
	s.cancel()
	go func() {
		if r := <-s.got; r.o != nil {
			_ = r.o.t.Close()
		}
	}()
}

func (m saved) overSSH() bool { return m.Addr != "" && !trpclient.IsURI(m.Addr) }

func (c *conn) mayTRP(m saved) bool {
	return m.TRPAddr != "" && m.TRPPin != "" && !(m.overSSH() && c.b.trpRests(m))
}

func (c *conn) tryTRP(ctx context.Context, m saved) *trpTry {
	ctx, cancel := context.WithCancel(ctx)
	s := &trpTry{cancel: cancel, got: make(chan trpGot, 1)}
	go func() {
		defer cancel()
		o, detail, err := c.openTRP(ctx, m)
		if o != nil && ctx.Err() != nil {
			_ = o.t.Close()
			o, err = nil, ctx.Err()
		}
		s.got <- trpGot{o, detail, err}
	}()
	return s
}

func (c *conn) openTRP(ctx context.Context, m saved) (o *opened, detail string, err error) {
	pin, err := transport.ParsePin(m.TRPPin)
	if err != nil {
		return nil, "", errNoTRPPin
	}
	t, at, err := dial.DialTRP(ctx, dial.TRPConfig{Addrs: m.trpAddrs(), Tailnet: c.b.tailnet(), Pin: pin, Key: c.b.signer, Device: m.Device, ClientVersion: appVersion})
	hello := false
	if err == nil {
		o, detail, err = c.open(t, "tuios://", at)
		hello = err != nil
	} else {
		_, hello = errors.AsType[*dial.HelloError](err)
	}
	if hello && m.overSSH() && ctx.Err() == nil {
		c.b.restTRP(m)
	}
	return o, detail, err
}

var errNoTRPPin = errors.New("the pin of the TRP server is not known. Remove this machine and add it again with ?pin= in the address")

const sshAfter = 1500 * time.Millisecond

func (c *conn) connect(ctx context.Context) (o *opened, detail string, err error) {
	m := c.saved()
	if !c.mayTRP(m) {
		if !m.overSSH() {
			return nil, "", errNoTRPPin
		}
		return c.openSSH(m)
	}
	try := c.tryTRP(ctx, m)
	late := time.NewTimer(sshAfter)
	defer late.Stop()
	var beside *besideSSH
	var ssh <-chan *opened
	for {
		select {
		case r := <-try.got:
			if r.o != nil {
				if beside != nil {
					beside.drop()
				}
				return r.o, "", nil
			}
			if !m.overSSH() || ctx.Err() != nil {
				if beside != nil {
					beside.drop()
				}
				return nil, r.detail, r.err
			}
			log.Printf("%s: tuios:// did not connect, so ssh: %v", m.Name, r.err)
			if beside != nil {
				if o := <-ssh; o != nil {
					return o, "", nil
				}
			}
			return c.openSSH(m)
		case <-late.C:
			if m.overSSH() {
				beside = c.sshBeside(ctx)
				ssh = beside.up
			}
		case o := <-ssh:
			beside, ssh = nil, nil
			if o != nil {
				log.Printf("%s: tuios:// is slow, so ssh", m.Name)
				try.drop()
				return o, "", nil
			}
		}
	}
}

func (c *conn) openSSH(m saved) (o *opened, detail string, err error) {
	link, err := c.dialSSH(m)
	if err != nil {
		return nil, "", err
	}
	return c.open(link, "SSH", "")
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
	owner     *dc.Remote
	err       string
	closed    bool
	fit, sent [2]int
	fitTimer  *time.Timer
	resting   bool
	fitted    chan struct{}
	usedAt    time.Time
	held      []byte
	heldAt    time.Time
	late      []byte
	input     []byte
	full      bool
	parked    bool
	hidden    bool
	noRetry   bool
	notice    string
	sending   bool

	machine, session, window string

	up      func() bool
	nudge   func()
	sentAt  time.Time
	heardAt time.Time
	recent  []byte
	heard   int
	writing int
	offset  int64
	may     func() error
	denied  error
	refusal error
	typedAt time.Time

	offsets    bool
	frameSizes []int
	staleBusy  int
}

const (
	holdInput       = 10 * time.Second
	holdInputMax    = 4 << 10
	pendingInputMax = 1 << 20
)

const fitSettle = 250 * time.Millisecond

const leaseRenew = 10 * time.Second

const firstFit = 150 * time.Millisecond

const goneWait = 10 * time.Second

func (p *livePane) Fit(cols, rows int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fitted != nil {
		close(p.fitted)
		p.fitted = nil
	}
	if p.fit == [2]int{cols, rows} {
		return
	}
	p.fit = [2]int{cols, rows}
	if p.fitTimer != nil {
		p.fitTimer.Stop()
	}
	settle := fitSettle
	if p.sent == [2]int{} {
		settle = 0
	}
	p.fitTimer = time.AfterFunc(settle, func() { p.sendFit(false) })
}

func (p *livePane) Used() {
	p.mu.Lock()
	p.usedAt = time.Now()
	ps, denied, quiet := p.ps, p.denied, time.Since(p.heardAt) > answerWait
	p.mu.Unlock()
	if quiet && p.nudge != nil {
		go p.nudge()
	}
	if ps != nil && denied == nil {
		go p.sayUsed(ps)
	}
}

func (p *livePane) restStream() (*dc.PaneStream, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	held := p.sent != [2]int{}
	p.sent, p.resting = [2]int{}, true
	return p.ps, held
}

func (p *livePane) hush() {
	p.closeStream(nil)
}

func (p *livePane) closeStream(only *dc.PaneStream) {
	p.mu.Lock()
	ps := p.ps
	if ps == nil || only != nil && ps != only {
		p.mu.Unlock()
		return
	}
	p.ps, p.owner = nil, nil
	p.keepUnheardLocked()
	p.mu.Unlock()
	_ = ps.Close()
}

func (p *livePane) sayUsed(ps *dc.PaneStream) {
	if err := ps.Activity(); err != nil {
		log.Printf("pane activity: %v", err)
	}
}

func (p *livePane) awaitFit(ctx context.Context) {
	p.mu.Lock()
	fitted := p.fitted
	p.mu.Unlock()
	if fitted == nil {
		return
	}
	select {
	case <-fitted:
	case <-ctx.Done():
	case <-time.After(firstFit):
	}
}

func (p *livePane) sendFit(renew bool) {
	p.mu.Lock()
	ps, fit := p.ps, p.fit
	if ps == nil || p.resting || p.denied != nil || (!renew && fit == p.sent) || (renew && fit == [2]int{}) {
		p.mu.Unlock()
		return
	}
	p.sent = fit
	p.mu.Unlock()
	if err := ps.Lease(fit[0], fit[1]); err != nil {
		log.Printf("pane lease: %v", err)
	}
}

func (p *livePane) sendReport() {
	p.mu.Lock()
	ps := p.ps
	p.mu.Unlock()
	if ps == nil {
		return
	}
	go func() {
		if err := ps.Viewer(p.term.Report()); err != nil {
			log.Printf("pane viewer: %v", err)
		}
	}()
}

func (p *livePane) Term() *termview.Term { return p.term }

func (p *livePane) Err() string {
	p.mu.Lock()
	err, open := p.err, p.ps != nil
	p.mu.Unlock()
	if err == "" && open && p.up != nil && !p.up() {
		return phone.Offline
	}
	return err
}

func (p *livePane) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *livePane) Send(b []byte) {
	if len(b) == 0 {
		return
	}
	up := p.up == nil || p.up()
	p.mu.Lock()
	if p.closed || p.full {
		p.mu.Unlock()
		return
	}
	p.typedAt = time.Now()
	pending := len(p.input) + len(p.held) + len(p.late) + len(p.recent) - p.heard
	if len(b) > pendingInputMax-pending {
		p.full = true
		if len(p.held) > 0 {
			p.late, p.held = p.held, nil
		}
		p.mu.Unlock()
		p.changed()
		return
	}
	if len(p.late) > 0 || p.ps == nil || !up || len(p.held) > 0 {
		p.holdLocked(b)
		if p.kick != nil && (p.ps == nil && up || p.ps != nil && len(p.held) > 0) {
			poke(p.kick)
		}
		p.mu.Unlock()
		if !up && p.nudge != nil {
			go p.nudge()
		}
		p.changed()
		return
	}
	p.typeLocked(b)
	p.mu.Unlock()
}

func (p *livePane) typeLocked(b []byte) {
	if p.denied != nil {
		p.refusal = p.denied
		go p.askAgain()
		return
	}
	p.input = append(p.input, b...)
	if !p.sending {
		p.sending = true
		go p.sendInput()
	}
}

func (p *livePane) Refusal() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.full {
		return phone.ErrInputFull
	}
	return p.refusal
}

func (p *livePane) holdLocked(b []byte) {
	if len(p.late) > 0 || len(p.held)+len(b) > holdInputMax {
		p.late = append(append(p.late, p.held...), b...)
		p.held = nil
		return
	}
	if len(p.held) == 0 {
		p.heldAt = time.Now()
	}
	p.held = append(p.held, b...)
}

func (p *livePane) Unsent() (waiting, late int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.held), len(p.late)
}

func (p *livePane) InputState() (pending, saved bool, notice string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	writing := p.writing > 0 || len(p.input) > 0
	unheard := len(p.recent) > p.heard
	pending = writing || unheard || len(p.held)+len(p.late) > 0
	saved = p.full && !writing && unheard && len(p.late) == 0
	return pending, saved, p.notice
}

func (p *livePane) SetInputHidden(hidden bool) {
	p.mu.Lock()
	p.hidden = hidden
	p.mu.Unlock()
}

func (p *livePane) RetryBlocked() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.noRetry
}

func (p *livePane) DismissInputLimit(discardCopy bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.full || len(p.late)+len(p.held) > 0 {
		return
	}
	if discardCopy {
		if p.writing > 0 || len(p.input) > 0 {
			return
		}
		p.recent, p.heard, p.frameSizes = nil, 0, nil
	}
	p.full = false
}

func (p *livePane) ParkInput(park bool) {
	p.mu.Lock()
	if p.parked == park {
		p.mu.Unlock()
		return
	}
	p.parked = park
	p.mu.Unlock()
	if park {
		p.hush()
		p.changed()
	} else if p.kick != nil {
		poke(p.kick)
	}
}

func (p *livePane) SendUnsent() {
	if p.up != nil && !p.up() {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ps == nil || p.closed || p.noRetry || len(p.late) == 0 {
		return
	}
	p.typedAt = time.Now()
	p.typeLocked(p.late)
	if p.denied == nil {
		p.late, p.full, p.notice = nil, false, ""
	}
}

func (p *livePane) DropUnsent() {
	p.mu.Lock()
	p.late, p.held, p.full, p.notice = nil, nil, false, ""
	p.noRetry = false
	p.mu.Unlock()
}

func (p *livePane) sendInput() {
	for {
		p.mu.Lock()
		ps := p.ps
		if ps == nil || len(p.input) == 0 {
			p.sending = false
			p.mu.Unlock()
			return
		}
		n := min(len(p.input), dc.PaneStreamMaxInput)
		b := p.input[:n]
		p.input = p.input[n:]
		if len(p.input) == 0 {
			p.input = nil
		}
		if p.heard > 0 {
			p.recent, p.heard = p.recent[p.heard:], 0
			p.frameSizes = p.frameSizes[:0]
			if len(p.recent) > 0 {
				p.frameSizes = append(p.frameSizes, len(p.recent))
			}
		}
		if len(p.recent) == 0 && p.nudge != nil {
			p.sentAt = time.Now()
			time.AfterFunc(echoWait, p.askIfUnheard)
		}
		p.recent = append(p.recent, b...)
		at := int64(-1)
		if p.offsets {
			at = p.offset
		}
		p.offset += int64(len(b))
		p.frameSizes = append(p.frameSizes, len(b))
		p.writing = len(b)
		p.mu.Unlock()
		p.inputOrKeep(ps, at, b)
	}
}

const echoWait = 800 * time.Millisecond

func (p *livePane) askIfUnheard() {
	p.mu.Lock()
	quiet := len(p.recent) > p.heard && p.heardAt.Before(p.sentAt)
	p.mu.Unlock()
	if quiet {
		p.nudge()
	}
}

func (p *livePane) inputOrKeep(ps *dc.PaneStream, at int64, b []byte) {
	var err error
	if at >= 0 {
		err = ps.InputAt(at, b)
	} else {
		err = ps.Input(b)
	}
	p.mu.Lock()
	if p.ps != ps || p.writing == 0 {
		p.mu.Unlock()
		return
	}
	p.writing = 0
	if err != nil {
		p.keepUnheardLocked()
	}
	settled := p.full && len(p.input) == 0
	p.mu.Unlock()
	if err != nil || settled {
		p.changed()
	}
}

func (p *livePane) keepUnheardLocked() {
	if p.heard < len(p.recent) || len(p.input) > 0 {
		if p.notice == "" && p.hidden && p.heard < len(p.recent) {
			p.noRetry = true
		}
		if p.noRetry || p.notice == "" {
			p.notice = "The text may have arrived"
		}
		p.late = slices.Concat(p.recent[p.heard:], p.input, p.held, p.late)
		p.input, p.held = nil, nil
	}
	p.recent, p.heard, p.writing, p.frameSizes = nil, 0, 0, nil
}

func (p *livePane) followingFramesLocked(refused int64) {
	for _, n := range slices.Backward(p.frameSizes) {
		if refused <= int64(n) {
			return
		}
		if !p.offsets {
			p.noRetry = true
			return
		}
		refused -= int64(n)
		p.staleBusy++
	}
}

func (p *livePane) inputFrame(kind byte, payload []byte) {
	p.mu.Lock()
	p.heardAt = time.Now()
	if kind == dc.PaneFrameOutput && !p.hidden {
		p.heard = len(p.recent) - p.writing
	}
	p.mu.Unlock()
	if kind != dc.PaneFrameError {
		return
	}
	var reply struct {
		Code     string
		Message  string
		Accepted *int64
	}
	if err := json.Unmarshal(payload, &reply); err != nil {
		log.Printf("pane %s: %s", p.window, payload)
		return
	}
	p.mu.Lock()
	switch reply.Code {
	case "busy":
		if p.staleBusy > 0 {
			p.staleBusy--
			break
		}
		if reply.Accepted != nil && *reply.Accepted >= 0 && *reply.Accepted <= p.offset {
			refused := p.offset - *reply.Accepted
			if refused > int64(len(p.recent)) {
				p.full = true
				p.noRetry = true
			}
			p.heard = int(max(0, int64(len(p.recent))-refused))
			p.offset = *reply.Accepted
			if refused > 0 {
				p.followingFramesLocked(refused)
				p.notice = "The pane refused the text"
			}
		} else {
			p.noRetry = true
			p.heard = 0
		}
		p.keepUnheardLocked()
	case "forbidden":
		p.keepUnheardLocked()
		go p.refused(reply.Message)
	default:
		p.mu.Unlock()
		log.Printf("pane %s: %s", p.window, payload)
		return
	}
	p.mu.Unlock()
	p.changed()
}

func (p *livePane) sendHeld(ps *dc.PaneStream) {
	if ps != nil && p.up != nil && !p.up() {
		return
	}
	p.mu.Lock()
	if len(p.held) == 0 {
		p.mu.Unlock()
		return
	}
	switch {
	case time.Since(p.heldAt) > holdInput || p.denied != nil:
		p.late, p.held = p.held, nil
	case ps != nil && p.ps == ps:
		p.typeLocked(p.held)
		p.held = nil
	}
	p.mu.Unlock()
	p.changed()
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
	if p.fitTimer != nil {
		p.fitTimer.Stop()
	}
	p.mu.Unlock()
	p.hush()
}

func (p *livePane) fail(msg string) {
	p.mu.Lock()
	p.err = msg
	p.mu.Unlock()
	p.changed()
}

func (p *livePane) end(msg string) {
	p.mu.Lock()
	p.closed = true
	p.input, p.held, p.late, p.recent = nil, nil, nil, nil
	p.frameSizes = nil
	p.heard, p.writing, p.full, p.notice = 0, 0, false, ""
	p.noRetry = false
	p.mu.Unlock()
	p.fail(msg)
}

func paneEnd(reason string) (words string, ended bool) {
	kind, code, _ := strings.Cut(reason, " ")
	switch {
	case kind == "closed":
		return "The pane closed.", true
	case kind == "exited" && code == "0":
		return "The program in the pane ended.", true
	case kind == "exited":
		return "The program in the pane ended with exit code " + code + ".", true
	case kind == "killed":
		return "Signal " + code + " stopped the program in the pane.", true
	}
	return "", false
}

func paneGone(err error) bool {
	ve, ok := errors.AsType[*dc.VerbCallError](err)
	return ok && (ve.Code == "window_not_found" || ve.Code == "session_not_found")
}

func (p *livePane) run(ctx context.Context) {
	wait := time.Second
	note := "Connecting."
	for ctx.Err() == nil {
		var pauseSeq uint64
		var quiet bool
		if b := p.b; b != nil {
			b.mu.Lock()
			pauseSeq, quiet = b.pauseSeq, b.quiet || b.paused
			b.mu.Unlock()
		}
		p.mu.Lock()
		parked := p.parked
		p.mu.Unlock()
		if quiet || parked {
			select {
			case <-ctx.Done():
				return
			case <-p.kick:
			}
			wait = time.Second
			continue
		}
		r, err := p.remote()
		if err == nil {
			var closed bool
			closed, err = p.stream(ctx, r, pauseSeq)
			if closed || ctx.Err() != nil {
				return
			}
			if err == nil {
				wait = time.Second
				note = phone.Offline
			}
		}
		if paneGone(err) {
			wait = goneWait
			p.end("The pane closed.")
		} else if dc.VerbErrCode(err) == "forbidden" {
			p.fail(phone.Refused(p.machine, "list", err))
		} else {
			p.fail(note)
		}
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

var newerParams = []string{"yield", "images", "viewer", "cell_width", "cell_height"}

const (
	imageCellW = 16
	imageCellH = 36
)

func openPaneStream(ctx context.Context, open func(context.Context, map[string]any) (*dc.PaneStream, dc.PaneStreamReply, error), params map[string]any) (*dc.PaneStream, dc.PaneStreamReply, error) {
	ps, reply, err := open(ctx, params)
	for range newerParams {
		ve, ok := errors.AsType[*dc.VerbCallError](err)
		if !ok || ve.Code != "invalid_params" || ve.Hint == nil || !slices.Contains(newerParams, ve.Hint.Param) || params[ve.Hint.Param] == nil {
			break
		}
		delete(params, ve.Hint.Param)
		if ve.Hint.Param == "yield" {
			delete(params, "lease_cols")
			delete(params, "lease_rows")
		}
		ps, reply, err = open(ctx, params)
	}
	return ps, reply, err
}

func leaseRefused(err error, params map[string]any) bool {
	_, leases := params["lease_cols"]
	return leases && dc.VerbErrCode(err) == "forbidden" && slices.Contains(appui.MissingGrant(err).Missing, "write")
}

func (p *livePane) publishStream(ctx context.Context, r *dc.Remote, ps *dc.PaneStream, fit [2]int, denied error, pauseSeq uint64, offsets bool) (used, ok bool) {
	if b := p.b; b != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, registered := b.panes[p]; !registered || b.quiet || b.pauseSeq != pauseSeq {
			return false, false
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil || p.parked {
		return false, false
	}
	p.ps, p.owner = ps, r
	p.err, p.sent, p.closed, p.resting = "", fit, false, false
	p.offset, p.staleBusy, p.offsets = 0, 0, offsets
	p.denied = denied
	if denied == nil {
		p.refusal = nil
	}
	return time.Since(p.usedAt) < holdInput, true
}

func (p *livePane) stream(ctx context.Context, r *dc.Remote, pauseSeq uint64) (closed bool, err error) {
	denied := p.deniedNow()
	if denied == nil {
		p.awaitFit(ctx)
	}
	report := p.term.Report()
	params := map[string]any{
		"session": p.session, "window": p.window, "yield": true, "images": true, "viewer": report,
		"cell_width": imageCellW, "cell_height": imageCellH,
	}
	p.mu.Lock()
	fit := p.fit
	p.mu.Unlock()
	if denied != nil {
		fit = [2]int{}
	}
	if fit[0] > 0 && fit[1] > 0 {
		params["lease_cols"], params["lease_rows"] = fit[0], fit[1]
	}
	ps, reply, err := openPaneStream(ctx, r.OpenPane, params)
	if leaseRefused(err, params) {
		denied = err
		delete(params, "lease_cols")
		delete(params, "lease_rows")
		ps, reply, err = openPaneStream(ctx, r.OpenPane, params)
	}
	if err != nil {
		return false, err
	}
	used, published := p.publishStream(ctx, r, ps, fit, denied, pauseSeq, reply.InputOffsets)
	if !published {
		_ = ps.Close()
		return false, nil
	}
	p.sendFit(false)
	if used && denied == nil {
		p.sayUsed(ps)
	}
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
			case <-p.kick:
				p.sendHeld(ps)
			}
		}
	}()
	defer p.closeStream(ps)
	if reply.Cols > 0 && reply.Rows > 0 {
		p.term.Resize(reply.Cols, reply.Rows)
	}
	p.changed()
	for {
		kind, payload, err := ps.ReadFrame()
		if err != nil {
			return false, nil
		}
		p.inputFrame(kind, payload)
		switch kind {
		case dc.PaneFrameError:
			continue
		case dc.PaneFrameEnd:
			if words, ended := paneEnd(string(payload)); ended {
				p.end(words)
				return true, nil
			}
			log.Printf("pane %s: the stream ended: %s", p.window, payload)
			return false, nil
		}
		p.term.Apply(kind, payload)
	}
}
