package tailnet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/logtail"
	"tailscale.com/tsnet"
)

// Phase is how far the node is.
type Phase string

// The phases.
const (
	// Off is a node with no sign-in.
	Off Phase = "off"
	// Starting is a node on its way to the tailnet.
	Starting Phase = "starting"
	// SignIn waits for the person to sign in at Status.URL.
	SignIn Phase = "sign-in"
	// Approval waits for an admin of the tailnet to approve the device.
	Approval Phase = "approval"
	// On is a node in its tailnet.
	On Phase = "on"
	// Asleep is a signed-in node that does not run, as the app is in the
	// background.
	Asleep Phase = "asleep"
)

// Status is the node, for the screen.
type Status struct {
	Phase Phase
	// URL is the page to sign in at. It is set in the phase SignIn, a moment
	// after it begins.
	URL string
	// Account is who signed in, and Name the name of this device in the
	// tailnet.
	Account, Name string
	// Expires is when the tailnet asks for a new sign-in. Zero is never.
	Expires time.Time
	// Expired is set when the sign-in ended by itself, so the person must sign
	// in again.
	Expired bool
	// Problem is why the node did not start, or why Tailscale refused the
	// sign-in in the phase SignIn. Else it is empty.
	Problem string
}

// Config sets up a Node.
type Config struct {
	// Dir holds the files of the node and nothing else. SignOut empties it.
	Dir string
	// Key seals the state, the node key with it. It has 32 bytes and comes
	// from the key store of the system.
	Key func() ([]byte, error)
	// ControlURL is the control server. Empty is the one of Tailscale.
	ControlURL string
	// Logf, when set, gets the log of the node, without keys and links.
	Logf func(format string, args ...any)
}

// Node is a Tailscale node in this process. It opens connections and takes
// none: the tailnet cannot reach the device through it. It is safe for use from many
// goroutines.
type Node struct {
	cfg Config

	op sync.Mutex

	mu      sync.Mutex
	name    func() string
	changed func()
	run     *running
	store   *sealed
	st      Status
	joined  bool
	moved   chan struct{}

	pathMu sync.Mutex
	paths  map[netip.Addr]bool
	pathAt time.Time
}

type running struct {
	srv    *tsnet.Server
	lc     *local.Client
	ctx    context.Context
	cancel context.CancelFunc
	names  map[string]netip.Addr
}

var errOff = errors.New("this device is not signed in to Tailscale")

// New reads the saved sign-in. It starts nothing.
func New(cfg Config) *Node {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	n := &Node{cfg: cfg, st: Status{Phase: Off}, moved: make(chan struct{}), name: func() string { return "tuios" }, changed: func() {}}
	if _, err := os.Stat(filepath.Join(cfg.Dir, stateFile)); err != nil {
		return n
	}
	if err := n.open(); err != nil {
		cfg.Logf("tailnet: %v", err)
		return n
	}
	if _, err := n.store.ReadState(joinedKey); err == nil {
		n.joined, n.st.Phase = true, Asleep
	}
	return n
}

// Use sets the name of this device in the tailnet, which the first sign-in
// keeps, and what runs after each change of Status. Call it before Wake and
// SignIn.
func (n *Node) Use(name func() string, changed func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.name, n.changed = name, changed
}

func (n *Node) hostname() string {
	if name, err := n.store.ReadState(nameKey); err == nil {
		return string(name)
	}
	n.mu.Lock()
	name := n.name
	n.mu.Unlock()
	is := name()
	if err := n.store.WriteState(nameKey, []byte(is)); err != nil {
		n.cfg.Logf("tailnet: save the name: %v", err)
	}
	return is
}

func (n *Node) open() error {
	if n.store != nil {
		return nil
	}
	if err := os.MkdirAll(n.cfg.Dir, 0o700); err != nil {
		return err
	}
	key, err := n.cfg.Key()
	if err != nil {
		return fmt.Errorf("the key store of the device: %w", err)
	}
	s, err := openStore(n.cfg.Dir, key)
	if errors.Is(err, errUnreadable) {
		n.cfg.Logf("tailnet: %v, so sign in again", err)
		err = nil
	}
	n.store = s
	return err
}

// Status is the node now.
func (n *Node) Status() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.st
}

// On reports whether a connection through the tailnet can work: this device
// is signed in, and nothing waits for a person.
func (n *Node) On() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.joined && (n.st.Phase == On || n.st.Phase == Starting)
}

func (n *Node) set(change func(st *Status)) {
	n.mu.Lock()
	old := n.st
	change(&n.st)
	same, changed := n.st == old, n.changed
	if !same {
		close(n.moved)
		n.moved = make(chan struct{})
	}
	n.mu.Unlock()
	if !same {
		changed()
	}
}

// SignIn starts the node if it does not run, and asks for a page to sign in
// at. Status has the page.
func (n *Node) SignIn() error {
	n.op.Lock()
	defer n.op.Unlock()
	if err := n.start(); err != nil {
		return err
	}
	n.mu.Lock()
	run, st := n.run, n.st
	n.mu.Unlock()
	if st.Phase != SignIn || st.URL != "" {
		return nil
	}
	n.set(func(st *Status) { st.Problem = "" })
	ctx, cancel := context.WithTimeout(run.ctx, 30*time.Second)
	defer cancel()
	return run.lc.StartLoginInteractive(ctx)
}

// Wake starts the node of a device that is signed in, and does not wait for
// it: a connection waits instead. It does nothing for another device.
func (n *Node) Wake() {
	n.mu.Lock()
	joined := n.joined
	n.mu.Unlock()
	if !joined {
		return
	}
	n.set(func(st *Status) {
		if st.Phase == Asleep {
			st.Phase = Starting
		}
	})
	go func() {
		n.op.Lock()
		defer n.op.Unlock()
		if err := n.start(); err != nil {
			n.cfg.Logf("tailnet: %v", err)
		}
	}()
}

// Sleep stops the node and keeps the sign-in, so it costs no battery. A
// sign-in that waits for the person goes on.
func (n *Node) Sleep() {
	n.op.Lock()
	defer n.op.Unlock()
	n.mu.Lock()
	joined := n.joined
	n.mu.Unlock()
	if joined {
		n.stop(Asleep)
	}
}

// Cancel stops a sign-in that the person does not finish.
func (n *Node) Cancel() {
	n.op.Lock()
	defer n.op.Unlock()
	n.mu.Lock()
	joined := n.joined
	n.mu.Unlock()
	if !joined {
		n.stop(Off)
	}
}

// Close stops the node.
func (n *Node) Close() {
	n.op.Lock()
	defer n.op.Unlock()
	n.mu.Lock()
	phase := Off
	if n.joined {
		phase = Asleep
	}
	n.mu.Unlock()
	n.stop(phase)
}

// SignOut ends the sign-in at the control server and deletes the keys of the
// node on this device. The keys are deleted also when the server does not
// answer, and the error says so.
func (n *Node) SignOut(ctx context.Context) error {
	n.op.Lock()
	defer n.op.Unlock()
	err := n.start()
	if err == nil {
		err = n.logout(ctx)
	}
	n.stop(Off)
	n.mu.Lock()
	n.store, n.joined = nil, false
	n.mu.Unlock()
	return errors.Join(err, os.RemoveAll(n.cfg.Dir))
}

func (n *Node) logout(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	n.mu.Lock()
	run := n.run
	n.mu.Unlock()
	return run.lc.Logout(ctx)
}

func (n *Node) start() error {
	n.mu.Lock()
	run, joined := n.run, n.joined
	n.mu.Unlock()
	if run != nil {
		return nil
	}
	n.set(func(st *Status) { *st = Status{Phase: Starting, Account: st.Account, Name: st.Name} })
	run, err := n.launch()
	if err != nil {
		err = errors.New(clean(err.Error()))
		phase := Off
		if joined {
			phase = Asleep
		}
		n.set(func(st *Status) { st.Phase, st.Problem = phase, err.Error() })
		return err
	}
	n.mu.Lock()
	n.run = run
	n.mu.Unlock()
	go n.watch(run)
	return nil
}

func (n *Node) launch() (*running, error) {
	if err := n.open(); err != nil {
		return nil, err
	}
	envknob.SetNoLogsNoSupport()
	envknob.Setenv("TS_LOGS_DIR", n.cfg.Dir)
	logtail.Disable()
	logf := func(format string, args ...any) { n.cfg.Logf("%s", clean(fmt.Sprintf(format, args...))) }
	srv := &tsnet.Server{Dir: n.cfg.Dir, Store: n.store, Hostname: n.hostname(), ControlURL: n.cfg.ControlURL, Logf: logf, UserLogf: logf}
	if err := srv.Start(); err != nil {
		_ = srv.Close()
		return nil, err
	}
	lc, err := srv.LocalClient()
	if err != nil {
		_ = srv.Close()
		return nil, err
	}
	run := &running{srv: srv, lc: lc}
	run.ctx, run.cancel = context.WithCancel(context.Background())
	if _, err := lc.EditPrefs(run.ctx, &ipn.MaskedPrefs{Prefs: ipn.Prefs{ShieldsUp: true}, ShieldsUpSet: true}); err != nil {
		return nil, errors.Join(err, run.close())
	}
	return run, nil
}

func (r *running) close() error {
	err := r.lc.DisconnectControl(context.Background())
	r.cancel()
	_ = r.srv.Close()
	return err
}

func (n *Node) stop(phase Phase) {
	n.mu.Lock()
	run := n.run
	n.run = nil
	n.mu.Unlock()
	if run != nil {
		if err := run.close(); err != nil {
			n.cfg.Logf("tailnet: the node did not stop cleanly: %v", err)
		}
	}
	if n.store != nil {
		if err := n.store.flush(); err != nil {
			n.cfg.Logf("tailnet: the sign-in is not saved: %v", err)
		}
	}
	n.set(func(st *Status) {
		if phase == Off {
			*st = Status{}
		}
		st.Phase, st.URL = phase, ""
	})
}

func (n *Node) watch(run *running) {
	for run.ctx.Err() == nil {
		w, err := run.lc.WatchIPNBus(run.ctx, ipn.NotifyInitialState|ipn.NotifyPeerChanges)
		for err == nil {
			var note ipn.Notify
			if note, err = w.Next(); err == nil {
				n.took(run, note)
			}
		}
		if w != nil {
			_ = w.Close()
		}
		select {
		case <-run.ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (n *Node) took(run *running, note ipn.Notify) {
	if note.ErrMessage != nil && *note.ErrMessage != "" {
		words := clean(*note.ErrMessage)
		n.cfg.Logf("tailnet: %s", words)
		n.set(func(st *Status) {
			if st.Phase == SignIn {
				st.Problem, st.URL = words, ""
			}
		})
	}
	if note.State != nil {
		n.state(run, *note.State)
	} else if len(note.PeersChanged) > 0 || len(note.PeersRemoved) > 0 {
		n.learn(run)
	}
	if note.BrowseToURL != nil && *note.BrowseToURL != "" {
		n.set(func(st *Status) {
			if st.Phase != On {
				st.Phase, st.URL, st.Problem = SignIn, *note.BrowseToURL, ""
			}
		})
	}
}

func (n *Node) state(run *running, s ipn.State) {
	switch s {
	case ipn.Running:
		self := n.learn(run)
		n.mu.Lock()
		first := n.run == run && !n.joined
		if first {
			n.joined = true
		}
		store := n.store
		n.mu.Unlock()
		if first && store != nil {
			if err := errors.Join(store.WriteState(joinedKey, []byte("yes")), store.flush()); err != nil {
				n.cfg.Logf("tailnet: save the sign-in: %v", err)
			}
		}
		self.Phase = On
		n.set(func(st *Status) { *st = self })
	case ipn.NeedsLogin:
		n.mu.Lock()
		joined := n.joined
		n.mu.Unlock()
		n.set(func(st *Status) { st.Phase, st.Expired = SignIn, joined })
	case ipn.NeedsMachineAuth:
		n.set(func(st *Status) { st.Phase, st.URL = Approval, "" })
	case ipn.Starting:
		n.set(func(st *Status) { st.Phase, st.URL = Starting, "" })
	}
}

func (n *Node) learn(run *running) (self Status) {
	st, err := n.peers(run)
	if err != nil {
		return self
	}
	names := map[string]netip.Addr{}
	for _, p := range st.Peer {
		if ip, ok := address(p); ok {
			full := dnsName(p)
			short, _, _ := strings.Cut(full, ".")
			names[full] = ip
			if _, taken := names[short]; !taken {
				names[short] = ip
			}
		}
	}
	n.mu.Lock()
	run.names = names
	n.mu.Unlock()
	if st.Self != nil {
		self.Name, _, _ = strings.Cut(dnsName(st.Self), ".")
		self.Account = st.User[st.Self.UserID].LoginName
		if st.Self.KeyExpiry != nil {
			self.Expires = *st.Self.KeyExpiry
		}
	}
	return self
}

func (n *Node) peers(run *running) (*ipnstate.Status, error) {
	ctx, cancel := context.WithTimeout(run.ctx, 5*time.Second)
	defer cancel()
	return run.lc.Status(ctx)
}

func dnsName(p *ipnstate.PeerStatus) string {
	return strings.ToLower(strings.TrimSuffix(p.DNSName, "."))
}

func address(p *ipnstate.PeerStatus) (netip.Addr, bool) {
	ips := slices.Clone(p.TailscaleIPs)
	slices.SortFunc(ips, func(a, b netip.Addr) int { return cmp.Compare(a.BitLen(), b.BitLen()) })
	if len(ips) == 0 {
		return netip.Addr{}, false
	}
	return ips[0], true
}

// NetworkChanged tells the node that the device has another network now. name
// is the interface of the default route, or empty when it is not known.
func (n *Node) NetworkChanged(name string) {
	if name != "" {
		defaultRoute(name)
	}
	n.mu.Lock()
	run := n.run
	n.mu.Unlock()
	if run == nil {
		return
	}
	if m, ok := run.srv.Sys().NetMon.GetOK(); ok && m != nil {
		m.InjectEvent()
	}
}

var secrets = []*regexp.Regexp{
	regexp.MustCompile(`(tskey|hskey)-[A-Za-z0-9_-]+`),
	regexp.MustCompile(`https?://\S*/(a|auth|register|login)/\S+`),
	regexp.MustCompile(`\b[0-9a-f]{48,}\b`),
}

func clean(s string) string {
	for _, r := range secrets {
		s = r.ReplaceAllString(s, "[hidden]")
	}
	return s
}
