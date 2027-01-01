package federation

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Options configure a Manager.
type Options struct {
	// Dial opens the transport to a host. Zero means SSHDialer("ssh").
	Dial Dialer
	// DialStreams opens the link of a host whose transport is trp. Nil
	// reports such a host as unreachable.
	DialStreams StreamDialer
	// ClientName and ClientVersion identify this hub in the remote daemon's
	// log and in its handshake.
	ClientName    string
	ClientVersion string
	// X11Display returns the X display and Xauthority file a host with
	// forward_x11 forwards to, when the host names none. Nil uses DISPLAY and
	// XAUTHORITY of this process.
	X11Display func() (display, xauthority string)
	// Self is the name this machine gives for itself on every stream it
	// opens, in StreamOpen.From. The machine at the other end resolves its
	// link policy for this one from it. Empty sends none.
	Self string
	// VerbProtocol and MinVerbProtocol are the control protocol range this
	// build serves. A remote outside the range is reported as incompatible
	// rather than used.
	VerbProtocol    int
	MinVerbProtocol int
	// CallTimeout bounds one call on a live link. Zero means
	// DefaultCallTimeout.
	CallTimeout time.Duration
	// Heartbeat is how long a link may carry no frame before it is pinged,
	// and HeartbeatTimeout how long one ping waits for its reply. Zero means
	// DefaultHeartbeat and DefaultHeartbeatTimeout.
	Heartbeat        time.Duration
	HeartbeatTimeout time.Duration
	// InitialBackoff and MaxBackoff bound the redial cycle.
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	// ApprovalWait is how long one dial waits for the person to approve a
	// Tailscale SSH check before it gives up and dials again. Zero means
	// DefaultApprovalWait.
	ApprovalWait time.Duration
	// Log receives one line whenever a link drops, is kept through a failed
	// listing, or drops a stream for a reader that stopped reading. It is how
	// a person finds out which of those happened, which is the difference
	// between three different fixes. Nil logs nothing.
	Log func(format string, args ...any)
	// OnStatus is called when a host's link changes state, with the host's
	// name and the new state. It runs on the link's supervisor goroutine with
	// no lock held, so it must return quickly: it is how the daemon learns
	// that a host came up or went away without polling the listing. Nil
	// reports nothing.
	OnStatus func(host string, status Status)
	// OnMailHeld is called when a host's hello says something new about the
	// mail it keeps for this machine (MailHeld), and with a zero MailHeld
	// when the link goes down. Same rules as OnStatus. Nil reports nothing.
	OnMailHeld func(host string, held MailHeld)
	// Tailnet returns the socket of tailscaled, empty for the usual one, and
	// whether tuios may ask Tailscale. Nil asks on the usual socket.
	Tailnet func() (socket string, ok bool)

	// WatchNetwork calls up each time this machine gets a route to other
	// networks, until ctx ends. Links that are down then dial again now, and
	// links that are up ask their host at once. Nil watches nothing.
	WatchNetwork func(ctx context.Context, up func())

	now            func() time.Time
	stallLimit     time.Duration
	connStallLimit time.Duration
	linkQuietLimit time.Duration
}

// DefaultApprovalWait is how long a dial holds a connection that waits for a
// Tailscale SSH approval. The connection itself is the wait: when the person
// approves, the same ssh goes on, so the URL shown stays the one that works.
// A dial that gives up shows a new URL on the next one.
const DefaultApprovalWait = 10 * time.Minute

const defaultLinkQuietLimit = KeepaliveWindow + 15*time.Second

func (o Options) withDefaults() Options {
	if o.Dial == nil {
		o.Dial = SSHDialer("ssh")
	}
	if o.CallTimeout <= 0 {
		o.CallTimeout = DefaultCallTimeout
	}
	if o.Heartbeat <= 0 {
		o.Heartbeat = DefaultHeartbeat
	}
	if o.HeartbeatTimeout <= 0 {
		o.HeartbeatTimeout = DefaultHeartbeatTimeout
	}
	if o.InitialBackoff <= 0 {
		o.InitialBackoff = time.Second
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 60 * time.Second
	}
	if o.ApprovalWait <= 0 {
		o.ApprovalWait = DefaultApprovalWait
	}
	if o.now == nil {
		o.now = time.Now
	}
	if o.stallLimit <= 0 {
		o.stallLimit = defaultStallLimit
	}
	if o.connStallLimit <= 0 {
		o.connStallLimit = connectionStallLimit
	}
	if o.linkQuietLimit <= 0 {
		o.linkQuietLimit = defaultLinkQuietLimit
	}
	return o
}

// HostReport is one row of a host listing. It is the shape the daemon's
// list-hosts verb serialises and the shape the client's sidebar reads, so the
// CLI and the rail can never disagree about what a host's state is.
type HostReport struct {
	Host string `json:"host"`
	Addr string `json:"addr"`
	// Transport is ssh or trp.
	Transport string `json:"transport,omitempty"`
	Status    Status `json:"status"`
	// Reason is one plain sentence a user reads.
	Reason string `json:"reason,omitempty"`
	// Detail is the underlying message, usually ssh's own. It comes from
	// another machine, so it is bounded and it is data, never an instruction.
	Detail string `json:"detail,omitempty"`
	// Failure is the class of an ssh failure behind StatusUnreachable:
	// host_key_new, host_key_changed, auth, dns, refused or timeout. Empty
	// when ssh's words match no class. Fix says what to do about it, and
	// FixCommand is the command in Fix, empty when no command fixes it.
	Failure    SSHFailure `json:"failure,omitempty"`
	Fix        string     `json:"fix,omitempty"`
	FixCommand string     `json:"fix_command,omitempty"`
	// ApprovalURL is where the person approves a Tailscale SSH check that
	// the link waits on. It is set only while Status is StatusApproval.
	ApprovalURL string `json:"approval_url,omitempty"`
	// ApprovalRefused says the link waits for a sign-in and the banner named
	// an address that is not a Tailscale login origin, so ApprovalURL is
	// empty. See SignInURLAllowed.
	ApprovalRefused bool   `json:"approval_refused,omitempty"`
	DaemonVersion   string `json:"daemon_version,omitempty"`
	Protocol        int    `json:"protocol,omitempty"`
	MinProtocol     int    `json:"min_protocol,omitempty"`
	PID             int    `json:"pid,omitempty"`
	// Instance is the far daemon's run, as its hello named it. Two reports
	// with one instance are one daemon, whatever each table calls it. Empty
	// for a daemon too old to say, and while the link has not come up.
	Instance string `json:"instance,omitempty"`
	// Command is the tuios binary the link runs on the host: the configured
	// command, or the path the link found on its last dial that reached one.
	// Empty until a dial has reached one.
	Command string `json:"command,omitempty"`
	// Sessions is what the handshake reported when the link came up. It is a
	// handshake fact, not a live count; a listing that needs the live set calls
	// Sessions on the manager.
	Sessions int `json:"sessions,omitempty"`
	// GroupsMissing names the groups the user on the host is in now that the
	// host's daemon lacks: new panes there do not get them. It comes from the
	// last hello on the link.
	GroupsMissing []string `json:"groups_missing,omitempty"`
	// LastOK and LastTry are Unix seconds, zero for never.
	LastOK  int64 `json:"last_ok,omitempty"`
	LastTry int64 `json:"last_try,omitempty"`
	// Drops counts the times this link went down after it had been up, and
	// DropReason says why the last one happened. A link that drops once an
	// hour and a link that has never dropped both report "up", and these two
	// fields are the only thing that tells them apart.
	Drops      int    `json:"drops,omitempty"`
	DropReason string `json:"drop_reason,omitempty"`
	// X11 says how X11 forwarding to the host stands, one plain sentence.
	// Empty when the host does not ask for it.
	X11 string `json:"x11,omitempty"`
	// Cores, Load1, MemPct and AgentsWorking are the far machine's load
	// from the last hello on the link, at LoadAt (Unix seconds). RTTMillis
	// is that hello's round trip. All are absent until a hello carried a
	// load: a daemon too old to send one never does.
	Cores         int     `json:"cores,omitempty"`
	Load1         float64 `json:"load1,omitempty"`
	MemPct        float64 `json:"mem_pct,omitempty"`
	AgentsWorking int     `json:"agents_working,omitempty"`
	// LoadOK is the far machine's Load.LoadOK: false when it could not read
	// Load1.
	LoadOK    *bool `json:"load_ok,omitempty"`
	LoadAt    int64 `json:"load_at,omitempty"`
	RTTMillis int64 `json:"rtt_ms,omitempty"`
	// Path is the state of the network path of a TRP link that is up. The
	// daemon fills it for a listing.
	Path *PathReport `json:"path,omitempty"`
	// Route is how Tailscale carries packets to the host. It is absent when
	// the link does not use a Tailscale address, and while Tailscale does not
	// say. The daemon fills it for a listing.
	Route *Route `json:"route,omitempty"`
	// Stalls counts streams this link dropped because nothing was reading
	// them. It is the one number that separates a slow client from a dead
	// machine, which would otherwise both read as a lost link.
	Stalls int `json:"stalls,omitempty"`
	// Events says how the hub follows the host's agents: "live" when it holds
	// a stream of the host's agent and Inbox events, "polling" when the host's
	// tuios is too old to stream them and listings are fetched on demand, and
	// empty while the link is not up. The daemon fills it; the link layer
	// knows nothing of events. EventsNote is the plain sentence that says
	// why, when it is not live.
	Events     string `json:"events,omitempty"`
	EventsNote string `json:"events_note,omitempty"`
	// Queued is how many messages this daemon holds for the host because its
	// link was down when they were sent. The daemon fills it; the link layer
	// knows nothing of mail.
	Queued int `json:"queued,omitempty"`
	// Muted says the Inbox keeps this host's finished, errored and mail rows
	// out. The daemon fills it; the link layer knows nothing of the Inbox.
	Muted bool `json:"muted,omitempty"`
}

// Up reports whether this host can be asked anything right now.
func (r HostReport) Up() bool { return r.Status == StatusUp }

// Answer is one host's result from a fan-out call. Exactly one of Result and
// Err is meaningful, and a host that failed is still in the list: a listing
// that dropped its unreachable hosts would be a listing that lies.
type Answer struct {
	Host   string
	Report HostReport
	Result json.RawMessage
	Err    error
}

// Manager holds the hub's links, one per configured host.
//
// Every method on it is non-blocking or bounded by the caller's context. There
// is no method that dials on demand: the supervisors own dialing, and a call
// against a host whose link is not up fails immediately with UnreachableError.
// That is what makes a powered-off machine cost a listing nothing.
type Manager struct {
	opts Options

	mu    sync.Mutex
	table *Table
	links map[string]*supervised
	off   map[string]bool

	ctx     context.Context
	cancel  context.CancelFunc
	started bool
	stopped bool
	routes  routeBook

	watching   bool
	netPending bool

	wg sync.WaitGroup
}

type supervised struct {
	link *link
	stop context.CancelFunc
	done chan struct{}
}

// New builds a manager over a host table. It dials nothing until Start.
func New(t *Table, opts Options) *Manager {
	return &Manager{table: t, opts: opts.withDefaults(), links: map[string]*supervised{}}
}

// Table returns the configured hosts. The table is replaced whole by SetTable,
// so a caller that holds the returned pointer keeps reading a consistent set.
func (m *Manager) Table() *Table {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.table
}

// Start launches one supervisor per host. It returns at once; the links come up
// in the background.
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.ctx, m.cancel = context.WithCancel(ctx)
	m.watching = false
	for _, name := range m.table.Names() {
		h, err := m.table.Lookup(name)
		if err != nil || m.off[name] {
			continue
		}
		m.startLink(h)
	}
	m.mu.Unlock()
}

func (m *Manager) startLink(h Host) {
	if watch, ctx := m.opts.WatchNetwork, m.ctx; watch != nil && !m.watching {
		m.watching = true
		m.wg.Go(func() { watch(ctx, m.networkBack) })
	}
	ctx, cancel := context.WithCancel(m.ctx)
	s := &supervised{link: newLink(h, m.opts), stop: cancel, done: make(chan struct{})}
	m.links[h.Name] = s
	m.wg.Go(func() {
		defer close(s.done)
		s.link.supervise(ctx)
	})
}

// TableChange is what SetTable did, so a caller can log or report it.
type TableChange struct {
	Added   []string
	Removed []string
	// Redialed are hosts whose settings changed, so the open link was torn down
	// and a new one opened against the new address.
	Redialed []string
}

// Changed reports whether anything moved.
func (c TableChange) Changed() bool {
	return len(c.Added) > 0 || len(c.Removed) > 0 || len(c.Redialed) > 0
}

// SetTable swaps the configured hosts on a running manager.
//
// This is what makes an edit to the [hosts] table take effect without a daemon
// restart. A host that is new gets a link, a host that is gone has its link
// closed and its supervisor ended, and a host whose address or ssh settings
// changed is torn down and dialed again, because the old link is a connection
// to the machine the user just stopped naming.
//
// A host that did not change keeps the link it has. That is what stops a save
// of an unrelated config line from dropping every session listing on the rail
// for a second, and it is why the comparison is per host rather than a swap of
// the whole set.
//
// Every ended supervisor is waited for before this returns, so repeated edits
// cannot leave goroutines or ssh children behind.
func (m *Manager) SetTable(t *Table) TableChange {
	if t == nil {
		t = &Table{}
	}
	var change TableChange
	var wait []*supervised

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return change
	}
	old := m.table
	m.table = t

	for _, name := range old.Names() {
		prev, _ := old.Lookup(name)
		next, err := t.Lookup(name)
		switch {
		case err != nil:
			change.Removed = append(change.Removed, name)
			delete(m.off, name)
		case sameHost(prev, next):
			continue
		default:
			change.Redialed = append(change.Redialed, name)
		}
		if s := m.links[name]; s != nil {
			delete(m.links, name)
			s.stop()
			wait = append(wait, s)
		}
	}

	for _, name := range t.Names() {
		if _, err := old.Lookup(name); err == nil {
			continue
		}
		change.Added = append(change.Added, name)
	}

	if m.started {
		for _, name := range append(append([]string{}, change.Added...), change.Redialed...) {
			h, err := t.Lookup(name)
			if err != nil || m.off[name] {
				continue
			}
			m.startLink(h)
		}
	}
	m.mu.Unlock()

	for _, s := range wait {
		s.link.mu.Lock()
		down := s.link.tearDown
		s.link.mu.Unlock()
		if down != nil {
			down()
		}
		<-s.done
	}
	return change
}

// SameHost reports whether two host entries would dial the same way, names,
// addresses and transports compared as the table keeps them.
func SameHost(a, b Host) bool {
	a.Addr, b.Addr = strings.TrimSpace(a.Addr), strings.TrimSpace(b.Addr)
	a.Transport, b.Transport = keptTransport(a.Transport), keptTransport(b.Transport)
	return sameHost(a, b)
}

func keptTransport(t string) string {
	if t = strings.ToLower(strings.TrimSpace(t)); t == "" {
		return TransportSSH
	}
	return t
}

func sameHost(a, b Host) bool {
	if a.Addr != b.Addr || a.Command != b.Command || a.ConnectTimeout != b.ConnectTimeout || a.Transport != b.Transport || a.TRPAddr != b.TRPAddr {
		return false
	}
	if a.ForwardX11 != b.ForwardX11 || a.ForwardX11Trusted != b.ForwardX11Trusted || a.X11Display != b.X11Display {
		return false
	}
	if len(a.SSHOptions) != len(b.SSHOptions) {
		return false
	}
	for i := range a.SSHOptions {
		if a.SSHOptions[i] != b.SSHOptions[i] {
			return false
		}
	}
	return true
}

// Stop ends every link and waits for the supervisors.
func (m *Manager) Stop() {
	m.mu.Lock()
	m.stopped = true
	cancel := m.cancel
	links := make([]*supervised, 0, len(m.links))
	for _, s := range m.links {
		links = append(links, s)
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	for _, s := range links {
		s.link.mu.Lock()
		down := s.link.tearDown
		s.link.mu.Unlock()
		if down != nil {
			down()
		}
	}
	m.wg.Wait()
}

// Resume starts the links again after Stop, under ctx. A daemon whose live
// upgrade did not go ahead stops its links before it and resumes them after.
func (m *Manager) Resume(ctx context.Context) {
	m.mu.Lock()
	m.started, m.stopped = false, false
	m.links = map[string]*supervised{}
	m.mu.Unlock()
	m.Start(ctx)
}

func (m *Manager) link(name string) *link {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.links[name]
	if s == nil {
		return nil
	}
	return s.link
}

// Probe asks the current heartbeat to check a host for an open view.
// A check never wakes a disconnected link or requests a sign-in.
func (m *Manager) Probe(host string) {
	l := m.link(host)
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.status == StatusUp && !l.viewProbe {
		l.viewProbe = true
		poke(l.probe)
	}
}

// Retry asks a host's link to dial again now instead of at the end of its
// backoff, and to keep its redial quick for a while if it waits for a
// Tailscale sign-in. It is what a person asks for when they open the sign-in
// page. A dial in progress is not cut short. ok is false for a name the
// manager has no link for.
func (m *Manager) Retry(host string) bool {
	l := m.link(host)
	if l == nil {
		return false
	}
	l.retry()
	return true
}

// Want says that something open here waits for a host that was up before. For
// the next few seconds its link dials again every eagerRetry and not at the end
// of a longer backoff. A host that refused the key or the login is not dialed
// more often: a person has to fix that first.
func (m *Manager) Want(host string) {
	if l := m.link(host); l != nil {
		l.want()
	}
}

func (m *Manager) networkBack() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.netPending {
		return
	}
	m.netPending = true
	time.AfterFunc(networkSettle, func() {
		m.mu.Lock()
		m.netPending = false
		links := slices.Collect(maps.Values(m.links))
		m.mu.Unlock()
		for _, s := range links {
			s.link.networkBack()
		}
	})
}

// PeerCame says that the host itself just opened a link to this machine, so it
// is on and reachable. A link that waits out its backoff dials again now. It
// does so once per MaxBackoff, for a host that can reach this machine and
// cannot be reached from it.
func (m *Manager) PeerCame(host string) {
	if l := m.link(host); l != nil {
		l.peerCame()
	}
}

// AskWaiting makes every link that holds an ssh to a host with no daemon ask
// that host again now, over the ssh it has, and waits until each answered or
// ctx ends. It dials nothing: a host whose link is down is left to its
// backoff, since a dial is a login. The hosts listing calls it, so a person
// who started the daemon on a machine sees it at once.
func (m *Manager) AskWaiting(ctx context.Context) {
	var wg sync.WaitGroup
	for _, name := range m.Table().Names() {
		if l := m.link(name); l != nil {
			wg.Go(func() { l.askWaiting(ctx) })
		}
	}
	wg.Wait()
}

// Reports snapshots every host. It waits, bounded by ctx, for hosts whose first
// attempt has not settled yet, so the first listing after the daemon starts
// says up or unreachable instead of connecting. A host still unsettled when ctx
// expires is reported as connecting, which is the truth.
func (m *Manager) Reports(ctx context.Context) []HostReport {
	names := m.Table().Names()
	out := make([]HostReport, 0, len(names))
	for _, name := range names {
		out = append(out, m.SettledReport(ctx, name))
	}
	return out
}

// SettledReport is Reports for one host. It does not wait for any other host.
func (m *Manager) SettledReport(ctx context.Context, host string) HostReport {
	l := m.link(host)
	if l == nil {
		return m.unlinkedReport(host)
	}
	select {
	case <-l.settled:
	case <-ctx.Done():
	}
	return l.report()
}

// Report snapshots one host without waiting for anything. ok is false for a
// name the manager has no link for.
func (m *Manager) Report(host string) (HostReport, bool) {
	l := m.link(host)
	if l == nil {
		if m.Disconnected(host) {
			return m.unlinkedReport(host), true
		}
		return HostReport{}, false
	}
	return l.report(), true
}

// Call runs one read verb on one host. An unknown name is ErrUnknownHost and a
// host that is not up is UnreachableError; both are final and neither waits.
func (m *Manager) Call(ctx context.Context, host, verb string, params any) (json.RawMessage, error) {
	if _, err := m.Table().Lookup(host); err != nil {
		return nil, err
	}
	l := m.link(host)
	if l == nil {
		return nil, m.unlinkedError(host)
	}
	select {
	case <-l.settled:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return l.call(ctx, verb, params)
}

// OpenConnection opens a connection to the daemon on one host, over that host's
// link. The far side answers with a fresh connection to its own daemon socket,
// so the result is a byte pipe to that daemon and nothing more: the caller
// speaks whichever daemon protocol it likes on it, and the caller is also the
// one that bounds and distrusts what comes back.
//
// An unknown name is ErrUnknownHost, a host that is not up is UnreachableError
// and a link with no room for another stream is RefusedError. All three are
// final, and none of them waits on a machine that is not there: the only wait
// is for a host whose first attempt has not settled yet, bounded by ctx.
func (m *Manager) OpenConnection(ctx context.Context, host string) (io.ReadWriteCloser, error) {
	return m.OpenConnectionAs(ctx, host, StreamOpen{})
}

// OpenConnectionAs is OpenConnection with what the hub says about the
// connection in the stream's open frame. See StreamOpen.
func (m *Manager) OpenConnectionAs(ctx context.Context, host string, info StreamOpen) (io.ReadWriteCloser, error) {
	if _, err := m.Table().Lookup(host); err != nil {
		return nil, err
	}
	l := m.link(host)
	if l == nil {
		return nil, m.unlinkedError(host)
	}
	select {
	case <-l.settled:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	stream, err := l.openConnection(info)
	if err != nil {
		return nil, err
	}
	return stream, nil
}

// CallAll runs one read verb on every configured host at once and returns every
// answer, failures included.
//
// This is what makes an aggregated listing degrade instead of failing: the
// hosts run concurrently, each is bounded by the same context, and one dead
// machine costs the command nothing but its own row. The results come back in
// the table's sorted order, so a listing does not reshuffle between runs.
func (m *Manager) CallAll(ctx context.Context, verb string, params any) []Answer {
	names := m.Table().Names()
	out := make([]Answer, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			a := Answer{Host: name}
			if l := m.link(name); l != nil {
				select {
				case <-l.settled:
				case <-ctx.Done():
				}
				a.Report = l.report()
			} else {
				a.Report = m.unlinkedReport(name)
			}
			if a.Report.Status != StatusUp {
				a.Err = &UnreachableError{Host: name, Status: a.Report.Status, Reason: a.Report.Reason}
				out[i] = a
				return
			}
			a.Result, a.Err = m.Call(ctx, name, verb, params)
			out[i] = a
		})
	}
	wg.Wait()
	return out
}

// LoadKnown reports whether r holds a load to rank the machine by.
func (r HostReport) LoadKnown() bool {
	return Load{Cores: r.Cores, LoadOK: r.LoadOK}.Known()
}
