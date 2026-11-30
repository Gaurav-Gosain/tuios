package federation

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// Status is what the hub currently knows about one host.
type Status string

const (
	// StatusConnecting means no attempt has settled yet. It is the state a host
	// is in for the first second of the daemon's life and no longer.
	StatusConnecting Status = "connecting"
	// StatusUp means the link is open and the remote daemon answered the
	// handshake.
	StatusUp Status = "up"
	// StatusUnreachable means the last attempt failed. The machine is off, ssh
	// refused, or the link died.
	StatusUnreachable Status = "unreachable"
	// StatusNoDaemon means ssh and the proxy worked and the remote machine has
	// no daemon running. Nothing is wrong with the link.
	StatusNoDaemon Status = "no_daemon"
	// StatusNoBinary means ssh worked and the link could not find tuios on the
	// machine: not on the PATH, not at any known install path, and not
	// through the login shell. The fix is on that machine, or is --command.
	StatusNoBinary Status = "no_tuios"
	// StatusIncompatible means the remote daemon speaks a control protocol this
	// build does not serve. Section 8: skew is normal, so it is reported as its
	// own state with both versions rather than as a failure.
	StatusIncompatible Status = "incompatible"
	// StatusReconnecting means the link was up, it dropped, and this daemon is
	// dialing again. It is not the same fact as unreachable: unreachable is a
	// machine that has not answered, and reconnecting is a machine that was
	// answering a moment ago and probably still is. A client that lost a
	// session to this state is coming back to it, and the rail says so rather
	// than showing the host as offline for the second it takes.
	//
	// Nothing is queued against it. Up is still the only state that can be
	// called, so a reconnecting host fails a call at once, exactly as an
	// unreachable one does.
	StatusReconnecting Status = "reconnecting"
	// StatusApproval means ssh reached the machine and Tailscale SSH holds the
	// login until the person approves it in a browser. The report carries
	// the URL. The dial keeps the connection open, so the link comes up as
	// soon as the person approves. See sshgate.go.
	StatusApproval Status = GateTailscaleCheck
)

// Handshake is what a remote daemon reported about itself. The field names
// match the daemon's own hello result, so it decodes straight off the wire.
type Handshake struct {
	Protocol      int    `json:"protocol"`
	MinProtocol   int    `json:"min_protocol"`
	DaemonVersion string `json:"daemon_version"`
	PID           int    `json:"pid"`
	// Instance names the far daemon's run. See HostReport.Instance.
	Instance string `json:"instance"`
	Sessions int    `json:"sessions"`
	// Load is the far machine's load as its hello said it, nil from a
	// daemon too old to say.
	Load *Load `json:"load,omitempty"`
}

// Load is how busy a machine is, as its daemon's hello says it.
type Load struct {
	// Cores is how many CPUs the machine has.
	Cores int `json:"cores"`
	// Load1 is the one-minute load average.
	Load1 float64 `json:"load1"`
	// MemPct is how much of the memory is in use, 0 to 100, 0 when unknown.
	MemPct float64 `json:"mem_pct,omitempty"`
	// Working is how many agents on the machine are working.
	Working int `json:"agents_working"`
	// LoadOK says whether the machine could read Load1. False when it could
	// not, as on a system tuios reads no load on: Load1 is then 0 and means
	// nothing. Absent from a daemon from before the field, which sent a
	// load it read.
	LoadOK *bool `json:"load_ok,omitempty"`
}

// Known reports whether l holds a load to rank a machine by.
func (l Load) Known() bool { return l.Cores > 0 && (l.LoadOK == nil || *l.LoadOK) }

// bounded is l with every value held to what a machine can report: the far
// daemon is untrusted.
func (l Load) bounded() Load {
	l.Cores = min(max(l.Cores, 0), 1<<16)
	l.Load1 = min(max(l.Load1, 0), 1<<20)
	l.MemPct = min(max(l.MemPct, 0), 100)
	l.Working = min(max(l.Working, 0), 1<<16)
	if l.Load1 != l.Load1 || l.MemPct != l.MemPct {
		// NaN.
		l.Load1, l.MemPct = 0, 0
	}
	return l
}

// link is one host's supervised connection. Exactly one supervisor goroutine
// owns the dial/redial cycle; every reader takes the mutex and sees a snapshot.
type link struct {
	host Host
	opts Options

	mu     sync.Mutex
	status Status
	// reason is the short sentence shown to a user. It is plain English on
	// purpose: it lands in `tuios hosts` and in the sidebar.
	reason string
	detail string
	// failure is the class of the ssh failure behind an unreachable status,
	// read from ssh's own words. Empty for any other status, and when the
	// words match no class. See sshfail.go.
	failure SSHFailure
	// approvalURL is the Tailscale SSH check URL while status is
	// StatusApproval.
	approvalURL string
	// approvalRefused says the banner named a sign-in address tuios does not
	// trust. See SignInURLAllowed.
	approvalRefused bool
	shake           Handshake
	// held is the mail the far machine holds for this one, from its last
	// hello. See MailHeld.
	held MailHeld
	// load is the far machine's load from its last hello, at loadAt, and
	// rtt the round trip of that hello. Zero until a hello carried one.
	load    Load
	loadAt  time.Time
	rtt     time.Duration
	lastOK  time.Time
	lastTry time.Time

	// drops counts the times a link that was up went down, and dropReason is
	// the plain sentence for the last of them. They are reported so a person
	// whose link keeps dropping can see how often and why, which is the
	// difference between a keepalive timeout, a stalled stream and a dead
	// sshd. Without them all three read as "the link closed".
	drops      int
	dropReason string
	// stalls counts streams dropped for a reader that stopped reading, over
	// the life of this link.
	stalls int
	// ctrlFailures counts control calls that failed in a row on the live
	// link. It resets on any call that answers.
	ctrlFailures int

	// ctrl is the live control stream's caller, nil unless status is up.
	ctrl *caller
	// mux is the live link's multiplexer, nil unless status is up. It is what
	// a connection to the remote daemon is opened on.
	mux *mux
	// tearDown ends the current attempt. The supervisor waits on it.
	tearDown func()

	// resolved is the tuios path the probe found on this host. It is kept for
	// the life of the link so a redial runs it directly instead of probing
	// again, and dropped when a dial that used it reached the machine and
	// still found no program there. Unused when the host has a configured
	// command.
	resolved string
	// command is the binary the last dial that reached one ran on the host,
	// for the report.
	command string

	// settled closes after the first attempt finishes either way, so a listing
	// can wait for first contact instead of reporting "connecting" forever.
	settled     chan struct{}
	settledOnce sync.Once

	// wake cuts the wait between two dials short. Retry sends on it.
	wake chan struct{}
	// probe asks the heartbeat of a link that is up to ping now. Retry sends
	// on it, so a person who asks for a host that looks up but is not finds
	// out in the heartbeat timeout instead of KeepaliveWindow.
	probe chan struct{}
	// lastProbe is when Retry last sent on probe.
	lastProbe time.Time
	// asked says Retry ran since the last dial started. The wait after a
	// failed dial then starts again from InitialBackoff.
	asked bool
	// lossNote is the sentence the heartbeat left when it ended the link.
	// The next drop report uses it in place of lossCause, which would blame
	// the ssh the teardown killed.
	lossNote string
	// fresh makes the next dial skip a shared ssh master. See Host.fresh.
	fresh bool
	// eagerUntil is when the quick redial that Retry asked for ends. Until
	// then a link that waits for a Tailscale sign-in dials again after
	// approvalRetry at most, so the new sign-in page shows up in seconds and
	// a link whose sign-in went through comes up without anyone asking.
	eagerUntil time.Time
	// waiting says the link holds an ssh to a host that has no daemon, and
	// asks the host again over it (see waitForDaemon). ask hands that loop
	// a request to ask now, which it closes once the answer is in.
	waiting bool
	ask     chan chan struct{}
}

func newLink(h Host, opts Options) *link {
	return &link{
		host:    h,
		opts:    opts,
		status:  StatusConnecting,
		reason:  "The link is starting.",
		settled: make(chan struct{}),
		wake:    make(chan struct{}, 1),
		probe:   make(chan struct{}, 1),
		ask:     make(chan chan struct{}, 1),
	}
}

func (l *link) markSettled() { l.settledOnce.Do(func() { close(l.settled) }) }

// set records a new state under the lock.
//
// Reaching any state other than connecting settles the link: a listing waits
// for first contact, and first contact is the moment the status is decided, not
// the moment the attempt ends. Settling only when the attempt ended would make
// every listing wait out its own context against a host that is working, which
// is the opposite of what the wait is for.
func (l *link) set(status Status, reason, detail string) {
	l.setFailure(status, reason, detail, "")
}

// setUnreachable is set for a dial that ssh itself gave up on. When ssh's
// words name a class of failure, the class's sentence replaces reason, so the
// person reads which of the six things went wrong instead of "did not answer".
func (l *link) setUnreachable(reason, detail string) {
	f := ClassifySSHFailure(detail)
	if f != "" {
		reason = f.Reason()
	}
	l.setFailure(StatusUnreachable, reason, detail, f)
}

// setFailure is set with the class of the failure.
func (l *link) setFailure(status Status, reason, detail string, failure SSHFailure) {
	l.mu.Lock()
	changed := l.status != status
	l.status = status
	l.reason = reason
	l.detail = detail
	l.failure = failure
	if status != StatusApproval {
		l.approvalURL = ""
		l.approvalRefused = false
	}
	if status == StatusUp {
		l.lastOK = l.opts.now()
	}
	l.mu.Unlock()
	if status != StatusConnecting {
		l.markSettled()
	}
	// Outside the lock, so a callback that reads the report cannot deadlock
	// on it. Only a change is reported: a redial that fails the same way
	// every backoff period is one fact, not one per attempt.
	if changed && l.opts.OnStatus != nil {
		l.opts.OnStatus(l.host.Name, status)
	}
	// What the far machine said it holds for this one is known only while
	// the link is up. A stale count is worse than none.
	if status != StatusUp {
		l.noteMailHeld(MailHeld{})
	}
}

// noteHello keeps the load a hello carried and the hello's round trip. A
// hello with no load leaves the last one as it was.
func (l *link) noteHello(load *Load, rtt time.Duration) {
	if load == nil {
		return
	}
	l.mu.Lock()
	l.load, l.loadAt, l.rtt = load.bounded(), time.Now(), rtt
	l.mu.Unlock()
}

// noteVersion keeps the version a heartbeat's hello named. A live upgrade
// on the far side swaps its daemon under the link: the ssh pipe and the
// proxy stay, the link is never dialed again, and the version the
// handshake named would go on being reported.
func (l *link) noteVersion(v string) {
	if v == "" {
		return
	}
	l.mu.Lock()
	l.shake.DaemonVersion = v
	l.mu.Unlock()
}

// MailHeld is what a far machine's hello says about mail it keeps for this
// machine because its own link here is down: how many messages, and that
// link's status there. It carries nothing of the mail itself: no sender, no
// subject, no text. The far machine answers it only for the machine the link
// connection named. Zero when nothing waits, and from an older daemon.
type MailHeld struct {
	Count  int    `json:"count,omitempty"`
	Status Status `json:"status,omitempty"`
}

// maxMailHeldCount bounds the count a far machine may claim.
const maxMailHeldCount = 100000

// bounded is h as this machine keeps it: a count in range and a status that
// is one of the names this build knows.
func (h MailHeld) bounded() MailHeld {
	if h.Count <= 0 {
		return MailHeld{}
	}
	h.Count = min(h.Count, maxMailHeldCount)
	switch h.Status {
	case StatusConnecting, StatusUp, StatusUnreachable, StatusNoDaemon, StatusNoBinary,
		StatusIncompatible, StatusReconnecting, StatusApproval:
	default:
		h.Status = ""
	}
	return h
}

// noteMailHeld keeps what the last hello said about held mail, and reports a
// change to OnMailHeld.
func (l *link) noteMailHeld(h MailHeld) {
	l.mu.Lock()
	changed := l.held != h
	l.held = h
	l.mu.Unlock()
	if changed && l.opts.OnMailHeld != nil {
		l.opts.OnMailHeld(l.host.Name, h)
	}
}

// loadStale reports whether the load is older than loadMaxAgeBeats
// heartbeats, so the
// heartbeat pings a busy link for a new one.
func (l *link) loadStale() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	// A daemon whose hello carries no load is not asked again for one.
	return !l.loadAt.IsZero() && time.Since(l.loadAt) > loadMaxAgeBeats*l.opts.Heartbeat
}

// report snapshots the link for a listing.
func (l *link) report() HostReport {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := HostReport{
		Host:            l.host.Name,
		Addr:            l.host.Addr,
		Status:          l.status,
		Reason:          l.reason,
		Detail:          l.detail,
		Failure:         l.failure,
		ApprovalURL:     l.approvalURL,
		ApprovalRefused: l.approvalRefused,
		DaemonVersion:   l.shake.DaemonVersion,
		Protocol:        l.shake.Protocol,
		MinProtocol:     l.shake.MinProtocol,
		PID:             l.shake.PID,
		Instance:        l.shake.Instance,
		Sessions:        l.shake.Sessions,
		Command:         l.command,
		Drops:           l.drops,
		DropReason:      l.dropReason,
		Stalls:          l.stalls,
	}
	if !l.loadAt.IsZero() {
		r.Cores, r.Load1, r.MemPct, r.AgentsWorking = l.load.Cores, l.load.Load1, l.load.MemPct, l.load.Working
		r.LoadOK = l.load.LoadOK
		r.LoadAt = l.loadAt.Unix()
		r.RTTMillis = max(l.rtt.Milliseconds(), 1)
	}
	if l.failure != "" {
		r.Fix = l.failure.Fix(l.host.Addr)
		r.FixCommand = l.failure.FixCommand(l.host.Addr, l.host.SSHOptions)
	}
	if !l.lastOK.IsZero() {
		r.LastOK = l.lastOK.Unix()
	}
	if !l.lastTry.IsZero() {
		r.LastTry = l.lastTry.Unix()
	}
	return r
}

// supervise runs the dial, serve, redial cycle until ctx ends.
func (l *link) supervise(ctx context.Context) {
	backoff := l.opts.InitialBackoff
	for {
		if ctx.Err() != nil {
			return
		}
		ok := l.attempt(ctx)
		l.markSettled()
		if ctx.Err() != nil {
			return
		}
		l.mu.Lock()
		asked := l.asked
		l.asked = false
		l.mu.Unlock()
		if ok || asked {
			backoff = l.opts.InitialBackoff
		} else if backoff < l.opts.MaxBackoff {
			backoff = min(backoff*2, l.opts.MaxBackoff)
		}
		wait := backoff
		if l.eager() {
			// The person just opened the sign-in page. A minute of backoff
			// here would leave them looking at a host that is still not up
			// after they signed in.
			wait = min(wait, approvalRetry)
		}
		if !l.waitToDial(ctx, wait) {
			return
		}
	}
}

// waitToDial waits wait before the next dial. Retry ends the wait, and so
// does a wake from sleep: the monotonic clock the wait runs on stops while
// the machine sleeps, so without the check a link that was waiting a minute
// before the sleep still waits out the rest of it after the wake. The wait
// is cut into heartbeat pieces to check the clocks, which costs a
// link that is down four wakeups a minute and a link that is up none. It
// reports false when ctx ends.
func (l *link) waitToDial(ctx context.Context, wait time.Duration) bool {
	clock := newSleepWatch()
	deadline := time.Now().Add(wait)
	t := time.NewTimer(min(wait, l.opts.Heartbeat))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-l.wake:
			return true
		case <-t.C:
		}
		if clock.slept() {
			l.logf("host %s: the computer woke from sleep, so the link is dialed now.", l.host.Name)
			l.mu.Lock()
			l.asked = true
			// A master connection from before the sleep is likely dead.
			l.fresh = true
			l.mu.Unlock()
			return true
		}
		left := time.Until(deadline)
		if left <= 0 {
			return true
		}
		t.Reset(min(left, l.opts.Heartbeat))
	}
}

// approvalRetry is the longest wait between two dials while a Retry is fresh
// and the link waits for a Tailscale sign-in.
const approvalRetry = 5 * time.Second

// retryWindow is how long a Retry keeps the redial quick.
const retryWindow = 2 * time.Minute

// retryMinGap is the least time between the start of a dial and a dial that
// Retry wakes.
const retryMinGap = 2 * time.Second

// retry ends the wait before the next dial, starts the backoff again from
// InitialBackoff, and keeps the redial quick for retryWindow while the link
// waits for a sign-in. A dial in progress is left alone: a dial that holds a
// Tailscale check open is the one that goes on when the person signs in.
//
// A link that is up is pinged at once instead. After a sleep a link can look
// up and carry nothing, and the ping is what finds that out in seconds.
//
// A wake within retryMinGap of the last dial's start, or a ping within
// retryMinGap of the last one, is dropped, so a caller that calls in a loop
// cannot make the link spawn ssh in a loop.
func (l *link) retry() {
	l.mu.Lock()
	now := l.opts.now()
	l.eagerUntil = now.Add(retryWindow)
	l.asked = true
	up := l.status == StatusUp
	recent := !l.lastTry.IsZero() && now.Sub(l.lastTry) < retryMinGap
	if up {
		recent = !l.lastProbe.IsZero() && now.Sub(l.lastProbe) < retryMinGap
		if !recent {
			l.lastProbe = now
		}
	}
	l.mu.Unlock()
	if recent {
		return
	}
	ch := l.wake
	if up {
		ch = l.probe
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// eager reports whether a fresh Retry keeps the redial quick.
func (l *link) eager() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status == StatusApproval && l.opts.now().Before(l.eagerUntil)
}

// attempt dials once, handshakes, and then blocks until the link dies. It
// returns whether the link was ever up, which is what decides whether the
// backoff resets.
func (l *link) attempt(ctx context.Context) bool {
	// The host dialed is the configured one, with the path an earlier probe
	// found filled in as its command. That is what makes a redial run the
	// binary directly: the probe happens once per link, not once per dial.
	h := l.host
	l.mu.Lock()
	l.lastTry = l.opts.now()
	h.fresh, l.fresh = l.fresh, false
	l.lossNote = ""
	fromCache := h.Command == "" && l.resolved != ""
	if fromCache {
		h.Command = l.resolved
	}
	l.mu.Unlock()

	holdDialForTest()
	dialCtx, cancelDial := context.WithTimeout(ctx, h.connectTimeout())
	defer cancelDial()

	tr, err := l.opts.Dial(dialCtx, h)
	if err != nil {
		l.setUnreachable("The host did not answer.", trimDetail(err.Error()))
		return false
	}

	closed := make(chan struct{})
	var closeOnce sync.Once
	closeAll := func() { closeOnce.Do(func() { _ = tr.Close(); close(closed) }) }
	defer closeAll()

	// The preamble read is bounded by the dial context, so a host that accepts
	// the connection and then says nothing is a failed dial rather than a
	// goroutine parked forever. This is the "accepts then hangs" case, and it
	// is the one that would otherwise look like success.
	br := bufio.NewReaderSize(tr, 32<<10)
	type preambleResult struct {
		note preambleNote
		err  error
	}
	preambleDone := make(chan preambleResult, 1)
	go func() {
		note, err := readPreamble(br)
		preambleDone <- preambleResult{note, err}
	}()
	var note preambleNote
	// The dial's deadline holds until Tailscale asks for an approval. Then the
	// approval wait replaces it: the connection is held open, and the same ssh
	// goes on when the person approves. See sshgate.go.
	waitCtx := dialCtx
	gateTick := time.NewTicker(gatePoll)
	defer gateTick.Stop()
	var waitedGate *SSHGate
preamble:
	for {
		select {
		case res := <-preambleDone:
			note = res.note
			if res.err != nil {
				exited, code := awaitChildExit(tr)
				gate := ParseSSHGate(tr.Diagnostic(), l.host.TailscaleLogin)
				switch {
				case gate != nil && gate.Kind == GateTailscalePolicy:
					l.set(StatusUnreachable, gate.Sentence(), trimDetail(tr.Diagnostic()))
				case gate != nil && gate.Kind == GateTailscaleCheck && !gate.Approved:
					l.setApproval("", false, "Tailscale ended the sign-in before you finished it. tuios asks again and shows a new sign-in page.")
				case note.missing:
					// The machine answered, ran the probe, and the probe found
					// nothing. That is a state of the machine, not of the link,
					// and it is reported as its own status so the listing says
					// where the problem is.
					l.set(StatusNoBinary, "The link cannot find tuios on the host.", trimDetail(tr.Diagnostic()))
				case exited && code == sshExitCode:
					// 255 is ssh's own code, so the words on stderr are
					// ssh's and say which failure it was.
					l.setUnreachable("The host did not answer.", trimDetail(tr.Diagnostic()))
				case exited:
					l.set(StatusUnreachable, "The host did not answer.", trimDetail(tr.Diagnostic()))
				default:
					l.set(StatusUnreachable, "The host did not answer as a tuios link.", trimDetail(tr.Diagnostic()))
				}
				// A cached path that reached the machine and ran nothing is
				// stale: the binary moved or was removed. The next dial probes
				// again. 255 is ssh's own code and means the machine was never
				// reached, so the path it knows is kept for when it is.
				if fromCache && exited && code != sshExitCode {
					l.mu.Lock()
					l.resolved = ""
					l.mu.Unlock()
				}
				return false
			}
			break preamble
		case <-gateTick.C:
			if waitedGate != nil {
				continue
			}
			if g := ParseSSHGate(tr.Diagnostic(), l.host.TailscaleLogin); g != nil && g.Kind == GateTailscaleCheck && !g.Approved {
				waitedGate = g
				l.setApproval(g.URL, g.Refused, g.WaitSentence())
				var cancelWait context.CancelFunc
				waitCtx, cancelWait = context.WithTimeout(ctx, l.opts.ApprovalWait)
				defer cancelWait()
				l.logf("host %s: Tailscale SSH waits for an approval at %s", l.host.Name, g.URL)
			}
		case <-waitCtx.Done():
			if waitedGate != nil {
				l.setApproval("", false, "The Tailscale sign-in page expired. tuios asks again and shows a new sign-in page.")
				return false
			}
			l.set(StatusUnreachable, "The host did not answer in time.", trimDetail(tr.Diagnostic()))
			// A dial that rides a dead master waits here, because the
			// master still answers on its socket. The next dial opens a
			// connection of its own. Without a master it is the same dial.
			if !h.fresh {
				l.mu.Lock()
				l.fresh = true
				l.mu.Unlock()
			}
			return false
		}
	}

	// What the far side runs is known now: the path the probe announced, or
	// the command that was sent when no probe ran.
	l.mu.Lock()
	l.command = h.command()
	if note.command != "" {
		l.command = note.command
		if l.host.Command == "" && cacheableRemotePath(note.command) {
			l.resolved = note.command
		}
	}
	l.mu.Unlock()

	// nil accept: the hub answers an inbound open with a close and never hands
	// a peer a stream. Section 1, invariant 1 of the design document.
	m := newMuxRW(br, tr, tr, nil, dialerFirstID)
	m.stallLimit = l.opts.stallLimit
	m.self = l.opts.Self
	m.onStall = func(id uint32) {
		l.mu.Lock()
		l.stalls++
		count := l.stalls
		l.mu.Unlock()
		l.logf("host %s: a stream stopped being read and was dropped. The link is still up. Streams dropped so far: %d.", l.host.Name, count)
	}
	muxDone := make(chan struct{})
	go func() {
		defer close(muxDone)
		_ = m.run()
	}()

	ctrl, err := m.Open()
	if err != nil {
		l.set(StatusUnreachable, "The link closed before it was used.", trimDetail(joinDetail(err.Error(), tr.Diagnostic())))
		return false
	}
	c := newCaller(ctrl)

	shakeCtx, cancelShake := context.WithTimeout(ctx, l.opts.CallTimeout)
	shakeAt := time.Now()
	shake, verr := handshake(shakeCtx, c, l.opts)
	shakeRTT := time.Since(shakeAt)
	cancelShake()
	if verr != nil && verr.status == StatusNoDaemon {
		l.set(verr.status, verr.reason, trimDetail(joinDetail(verr.detail, tr.Diagnostic())))
		_ = ctrl.Close()
		c, shake, shakeRTT, verr = l.waitForDaemon(ctx, m, muxDone, verr)
	}
	if verr != nil {
		l.mu.Lock()
		l.shake = shake
		l.mu.Unlock()
		l.set(verr.status, verr.reason, trimDetail(joinDetail(verr.detail, tr.Diagnostic())))
		closeAll()
		<-muxDone
		return false
	}

	// The load of a daemon this one can use, not of one it refused.
	l.noteHello(shake.Load, shakeRTT)
	l.mu.Lock()
	l.shake = shake
	l.ctrl = c
	l.mux = m
	l.tearDown = closeAll
	l.mu.Unlock()
	l.set(StatusUp, "The host is answering.", "")
	// A ping left over from a Retry before this dial is not a request for
	// this link.
	select {
	case <-l.probe:
	default:
	}
	go l.heartbeat(ctx, m, closed, closeAll)

	// Hold the link until it dies, the manager stops, or a call or the
	// heartbeat declared it hung and tore it down.
	select {
	case <-muxDone:
	case <-ctx.Done():
	case <-closed:
	}

	l.mu.Lock()
	l.ctrl = nil
	l.mux = nil
	l.tearDown = nil
	l.ctrlFailures = 0
	l.mu.Unlock()
	closeAll()
	<-muxDone

	if ctx.Err() != nil {
		return true
	}
	// Why the link went down, said in one sentence a person can act on. The
	// three causes need three different fixes and look identical from outside, so
	// the reason is worked out here rather than left as "the link closed".
	reason, detail := lossCause(tr, m.Err())
	l.mu.Lock()
	if l.lossNote != "" {
		reason, detail = l.lossNote, ""
	}
	l.drops++
	l.dropReason = reason
	drops := l.drops
	l.mu.Unlock()
	l.logf("host %s: the link dropped after %d up. %s %s", l.host.Name, drops, reason, detail)
	// Reconnecting, not unreachable. The machine answered a moment ago, this
	// daemon is about to dial it again, and a listing that called that offline
	// would be reporting a failure that has not happened yet.
	l.set(StatusReconnecting, reason, detail)
	return true
}

// gatePoll is how often a dial that waits for its preamble reads ssh's stderr
// for a Tailscale gate.
const gatePoll = 100 * time.Millisecond

// setApproval records a Tailscale SSH check the link waits on, with the URL
// that approves it. The URL is stored first, so a listing never sees the state
// without it.
//
// A new URL under the same status is reported to OnStatus as well. A client
// that opens the sign-in page for the person waits for that URL, and set only
// reports a change of status.
func (l *link) setApproval(url string, refused bool, reason string) {
	l.mu.Lock()
	moved := l.status == StatusApproval && (l.approvalURL != url || l.approvalRefused != refused)
	l.approvalURL = url
	l.approvalRefused = refused
	l.mu.Unlock()
	l.set(StatusApproval, reason, "")
	if moved && l.opts.OnStatus != nil {
		l.opts.OnStatus(l.host.Name, StatusApproval)
	}
}

// lossCause turns a dead link into the sentence its report carries.
//
// Three failures end a link and they are not the same event. ssh gave up, which
// its own stderr explains and its exit code confirms. The pipe ended with ssh
// still running, which is the far proxy or the far daemon going away. Or this
// side read a frame it could not use, which is a protocol fault and not a
// network one. Naming which is what lets a person fix the right thing.
func lossCause(tr Transport, muxErr error) (reason, detail string) {
	diag := trimDetail(tr.Diagnostic())
	exited, code := awaitChildExit(tr)
	switch {
	case exited && code == sshExitCode:
		return "The connection to the host ended. tuios is connecting again.", diag
	case exited:
		return "The tuios on the host stopped. tuios is connecting again.", trimDetail(joinDetail(diag, fmt.Sprintf("the remote command exited with %d", code)))
	case muxErr != nil && !errors.Is(muxErr, io.EOF) && !errors.Is(muxErr, io.ErrUnexpectedEOF) && !errors.Is(muxErr, ErrLinkClosed):
		return "The host sent something this link cannot read. tuios is connecting again.", trimDetail(joinDetail(muxErr.Error(), diag))
	default:
		return "The link to the host closed. tuios is connecting again.", diag
	}
}

// logf writes one line to whatever the manager was given, or nowhere.
func (l *link) logf(format string, args ...any) {
	if l.opts.Log != nil {
		l.opts.Log(format, args...)
	}
}

// awaitChildExit tells the two no-preamble failures apart. A child that has
// already exited is ssh giving up, or the remote tuios being missing, and its
// stderr says which. A child still running that never identified itself
// reached something that is not a tuios proxy. The exit code comes back with
// the answer, because it is what says whether ssh reached the machine.
//
// A transport that is not a child process is reported as still running, which
// is the answer that blames the link rather than the machine.
func awaitChildExit(tr Transport) (exited bool, code int) {
	er, ok := tr.(exitReporter)
	if !ok {
		return false, 0
	}
	// The pipe closing and the child being reaped are two events, and the pipe
	// wins the race often enough that asking once would misreport ssh's own
	// failure as a bad remote command. A child that is going to exit does so
	// within milliseconds of its pipe closing, so this waits a moment and no
	// longer.
	deadline := time.Now().Add(exitGrace)
	for {
		if exited, err := er.Exited(); exited {
			if ee, ok := errors.AsType[*exec.ExitError](err); ok {
				return true, ee.ExitCode()
			}
			return true, 0
		}
		if time.Now().After(deadline) {
			return false, 0
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// exitGrace is how long awaitChildExit waits for a child that closed its pipe
// to be reaped.
const exitGrace = 250 * time.Millisecond

// sshExitCode is what ssh exits with for its own failures: it could not reach
// the machine, or was refused by it. Any other code came from the far side.
const sshExitCode = 255

// waitForDaemon keeps the ssh of a link whose host is up with no daemon,
// and asks the host again over it until a daemon answers, the ssh ends, or
// ctx ends. It returns what the last ask returned.
//
// A dial to such a host costs a login: a new ssh, a new key authentication,
// and with an agent that asks for each one (1Password), a question to the
// person. Redialing it every backoff step asked them every minute (#1820).
// The proxy on the far side dials the daemon socket for each stream it is
// given, so a new control stream over the same ssh reaches a daemon that
// started since, and costs no login.
//
// The asks follow the dial backoff. Retry asks at once, and so does
// askWaiting, which the hosts listing calls. When the ssh ends (the network,
// a sleep) the link dials again as before, under the same backoff, so a host
// that keeps dropping still costs at most one login per backoff step. After
// a sleep the link asks at once, and a connection that does not answer is
// not reused: the next dial skips any shared master.
func (l *link) waitForDaemon(ctx context.Context, m *mux, muxDone <-chan struct{}, last *handshakeError) (*caller, Handshake, time.Duration, *handshakeError) {
	l.mu.Lock()
	l.waiting = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.waiting = false
		l.mu.Unlock()
		// A request that came as the wait ended is answered by what ends it.
		select {
		case done := <-l.ask:
			close(done)
		default:
		}
	}()
	// The host answered: a listing need not wait for this attempt to end.
	l.markSettled()

	backoff := l.opts.InitialBackoff
	for {
		var answered chan struct{}
		clock := newSleepWatch()
		deadline := time.Now().Add(backoff)
		t := time.NewTimer(min(backoff, l.opts.Heartbeat))
	wait:
		for {
			select {
			case <-ctx.Done():
				t.Stop()
				return nil, Handshake{}, 0, last
			case <-muxDone:
				t.Stop()
				return nil, Handshake{}, 0, last
			case <-l.wake:
				break wait
			case answered = <-l.ask:
				break wait
			case <-t.C:
			}
			if clock.slept() {
				break wait
			}
			left := time.Until(deadline)
			if left <= 0 {
				break wait
			}
			t.Reset(min(left, l.opts.Heartbeat))
		}
		t.Stop()

		c, shake, rtt, verr := l.askOver(ctx, m)
		if answered != nil {
			close(answered)
		}
		switch {
		case verr == nil:
			return c, shake, rtt, nil
		case verr.status == StatusNoDaemon:
			last = verr
			backoff = min(backoff*2, l.opts.MaxBackoff)
		default:
			// The ssh did not carry the ask. It is not used again.
			l.mu.Lock()
			l.fresh = true
			l.mu.Unlock()
			return nil, shake, 0, verr
		}
	}
}

// askOver opens a control stream over m and runs the handshake on it.
func (l *link) askOver(ctx context.Context, m *mux) (*caller, Handshake, time.Duration, *handshakeError) {
	l.mu.Lock()
	l.lastTry = l.opts.now()
	l.mu.Unlock()
	ctrl, err := m.Open()
	if err != nil {
		return nil, Handshake{}, 0, &handshakeError{status: StatusUnreachable, reason: "The link closed before it was used.", detail: err.Error()}
	}
	c := newCaller(ctrl)
	shakeCtx, cancel := context.WithTimeout(ctx, l.opts.CallTimeout)
	at := time.Now()
	shake, verr := handshake(shakeCtx, c, l.opts)
	rtt := time.Since(at)
	cancel()
	if verr != nil {
		_ = ctrl.Close()
	}
	return c, shake, rtt, verr
}

// askWaiting makes a link that waits for its host's daemon ask now, over the
// ssh it holds, and waits for the answer until ctx ends. A link that does not
// wait is left alone: for it an ask would be a new dial, and a new login.
// An ask within retryMinGap of the last one is not made again.
func (l *link) askWaiting(ctx context.Context) {
	l.mu.Lock()
	ok := l.waiting && (l.lastTry.IsZero() || l.opts.now().Sub(l.lastTry) >= retryMinGap)
	l.mu.Unlock()
	if !ok {
		return
	}
	done := make(chan struct{})
	select {
	case l.ask <- done:
	default:
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// handshakeError carries the state a failed handshake should leave behind.
type handshakeError struct {
	status Status
	reason string
	detail string
}

// handshake runs the hello verb and decides whether this daemon is usable.
func handshake(ctx context.Context, c *caller, opts Options) (Handshake, *handshakeError) {
	raw, err := c.call(ctx, "hello", map[string]any{
		"client":   opts.ClientName,
		"version":  opts.ClientVersion,
		"protocol": opts.VerbProtocol,
	})
	if err != nil {
		var rerr *RemoteError
		switch {
		case errors.As(err, &rerr) && rerr.Code == "unknown_verb":
			// A daemon from before the handshake verb. Usable, and its version
			// is simply not knowable from here.
			return Handshake{}, nil
		case errors.As(err, &rerr) && rerr.Code == "protocol_mismatch":
			return Handshake{}, &handshakeError{
				status: StatusIncompatible,
				reason: "The remote daemon refused this control protocol.",
				detail: rerr.Message,
			}
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, ErrStreamClosed):
			// The proxy answered and then closed the control stream without a
			// word, which is what it does when it cannot reach the daemon
			// socket. On a fresh link nothing else closes that stream, so this
			// is the machine being up with tuios not running on it.
			return Handshake{}, &handshakeError{
				status: StatusNoDaemon,
				reason: "The host is up and no tuios daemon is running on it.",
			}
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return Handshake{}, &handshakeError{
				status: StatusUnreachable,
				reason: "The remote daemon did not answer the handshake in time.",
			}
		default:
			return Handshake{}, &handshakeError{
				status: StatusUnreachable,
				reason: "The remote daemon did not answer the handshake.",
				detail: err.Error(),
			}
		}
	}

	var shake Handshake
	if err := jsonx.Unmarshal(raw, &shake); err != nil {
		return Handshake{}, &handshakeError{
			status: StatusIncompatible,
			reason: "The remote daemon sent a handshake this build cannot read.",
			detail: err.Error(),
		}
	}
	if shake.Protocol > 0 {
		if shake.Protocol < opts.MinVerbProtocol || shake.MinProtocol > opts.VerbProtocol {
			return shake, &handshakeError{
				status: StatusIncompatible,
				reason: fmt.Sprintf("The host speaks control protocol %d and this daemon serves %d to %d.",
					shake.Protocol, opts.MinVerbProtocol, opts.VerbProtocol),
				detail: "Upgrade tuios on one of the two machines.",
			}
		}
	}
	return shake, nil
}

// call runs one verb on this link. A link that is not up fails immediately,
// which is section 7's rule: nothing is queued and nothing waits on a machine
// that is not there.
func (l *link) call(ctx context.Context, verb string, params any) (json.RawMessage, error) {
	l.mu.Lock()
	c, status, reason := l.ctrl, l.status, l.reason
	l.mu.Unlock()
	if c == nil {
		return nil, &UnreachableError{Host: l.host.Name, Status: status, Reason: reason}
	}

	callCtx, cancel := context.WithTimeout(ctx, l.opts.CallTimeout)
	defer cancel()
	raw, err := c.call(callCtx, verb, params)
	if err == nil {
		l.mu.Lock()
		l.ctrlFailures = 0
		l.mu.Unlock()
		return raw, nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		l.controlStreamFailed(c)
	}
	return raw, err
}

// maxControlFailures is how many control calls may fail in a row on a link
// whose pipe is still carrying traffic before the link is torn down anyway.
// Three is enough to tell a slow answer from a wedged remote and small enough
// that a genuinely stuck daemon is redialed within a minute.
const maxControlFailures = 3

// controlStreamFailed runs when a call on the control stream did not answer.
//
// It does not tear the whole link down. The control stream is one stream among
// many on a shared pipe, and an attached session is another. A busy pane on a
// long link can miss the eight second listing deadline on its own, and the rail
// polls that listing every five seconds while it is open. Killing the ssh child
// on a miss would throw away the session the person is typing into.
//
// Instead the stream is replaced, because a stream with an unanswered request
// on it can never be reused, and the link is left alone while the pipe is
// still carrying frames. Only a pipe that has gone quiet, or a remote that has
// failed maxControlFailures calls in a row, ends the link.
func (l *link) controlStreamFailed(failed *caller) {
	l.mu.Lock()
	if l.ctrl != failed {
		// Another call already replaced this stream. Nothing to do, and
		// nothing to count twice.
		l.mu.Unlock()
		return
	}
	m, down := l.mux, l.tearDown
	l.ctrlFailures++
	failures := l.ctrlFailures
	l.mu.Unlock()

	if m != nil && failures < maxControlFailures && m.alive(l.opts.linkQuietLimit) {
		if s, err := m.Open(); err == nil {
			l.mu.Lock()
			if l.ctrl == failed {
				l.ctrl = newCaller(s)
				l.mu.Unlock()
				l.logf("host %s: a listing did not answer in time. The link is still carrying traffic, so it is kept and the control stream is replaced.", l.host.Name)
				return
			}
			l.mu.Unlock()
			_ = s.Close()
			return
		}
	}

	// The pipe is quiet or the remote has stopped answering. The status is set
	// here rather than left to the supervisor, which notices a moment later. A
	// listing taken in that moment would say the host is up when the call that
	// just failed proved otherwise.
	l.mu.Lock()
	l.ctrl = nil
	l.mu.Unlock()
	if down != nil {
		l.set(StatusUnreachable, "The host stopped answering.", "")
		l.logf("host %s: the link is being dialed again, because %d control calls in a row did not answer.", l.host.Name, failures)
		down()
	}
}

// openConnection opens a fresh stream on the live link. On the far side the
// proxy answers it by dialing that machine's daemon socket, so what comes back
// is a raw connection to the remote daemon: whatever is written on it reaches
// that daemon exactly as a local client's bytes would, and whatever the daemon
// writes comes back the same way.
//
// It is the one primitive under every verb that is not a listing. Nothing here
// reads or interprets what crosses; the caller that owns the two ends does.
//
// Like call, a link that is not up fails at once with UnreachableError. A link
// that is up but cannot take another stream fails with RefusedError, which is a
// different remedy: the machine is fine, this side has too many connections
// open to it.
func (l *link) openConnection(info StreamOpen) (*Stream, error) {
	l.mu.Lock()
	m, status, reason := l.mux, l.status, l.reason
	l.mu.Unlock()
	if m == nil {
		return nil, &UnreachableError{Host: l.host.Name, Status: status, Reason: reason}
	}
	// What this stream carries is an attached session, not a listing, so it
	// gets the limit that was chosen for one. See connectionStallLimit.
	//
	// It also gets a window, so a pane that writes faster than this side
	// reads waits for its own reader and never for the link's read loop,
	// which every other pane and every listing on the machine shares. The
	// limit then only applies to a proxy that predates windows.
	if !info.Bulk {
		info.Window = true
	}
	s, err := m.open(l.opts.connStallLimit, info)
	if err == nil {
		return s, nil
	}
	{
		if errors.Is(err, ErrTooManyStreams) {
			return nil, &RefusedError{Host: l.host.Name, Err: err,
				Reason: fmt.Sprintf("This daemon already holds %d connections to the host. Close one before you open another.", maxStreams)}
		}
		return nil, &UnreachableError{Host: l.host.Name, Status: StatusUnreachable, Reason: "The link to the host closed."}
	}
}

// RefusedError is what an open against a host that is up returns when the link
// itself cannot carry another connection. Like UnreachableError it is final.
type RefusedError struct {
	Host   string
	Reason string
	Err    error
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("host %s refused the connection. %s", e.Host, e.Reason)
}

func (e *RefusedError) Unwrap() error { return e.Err }

// UnreachableError is what a call against a host that is not up returns. It is
// final: the caller reports it, it does not retry a different name.
type UnreachableError struct {
	Host   string
	Status Status
	Reason string
}

func (e *UnreachableError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("host %s is %s. %s", e.Host, e.Status, e.Reason)
	}
	return fmt.Sprintf("host %s is %s", e.Host, e.Status)
}

// joinDetail folds a transport diagnostic onto an error string.
func joinDetail(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ": ")
}

// trimDetail bounds and flattens a detail line. It comes from another machine,
// so it is treated as data: newlines collapse, and it cannot be long enough to
// push anything off a listing.
func trimDetail(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	const limit = 200
	if len(s) > limit {
		return s[:limit] + "..."
	}
	return s
}

// holdDialForTest waits, before a link dials, while the file named by knob
// hold_host_dial exists. A test holds the first attempt with it to see what
// a client shows while it waits for the link. An ordinary run pays one map
// read per dial.
func holdDialForTest() {
	if hold := testknob.String("hold_host_dial"); hold != "" {
		testknob.WaitWhile(hold, 20*time.Millisecond, time.Minute)
	}
}
