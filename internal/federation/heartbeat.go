package federation

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	// DefaultHeartbeat is how long a link may carry no frame before the
	// heartbeat pings it (Options.Heartbeat). It is also how often a link
	// that waits to dial again checks for a wake from sleep.
	DefaultHeartbeat = 15 * time.Second
	// DefaultHeartbeatTimeout is how long one ping waits for its reply
	// (Options.HeartbeatTimeout).
	DefaultHeartbeatTimeout = 5 * time.Second
	heartbeatRetry          = time.Second
	heartbeatMisses         = 2
	sleepJump               = 5 * time.Second
	loadMaxAgeBeats         = 4
	resumeGrace             = 30 * time.Minute
	quietDown               = 10 * time.Second
)

// Resumer is a StreamLink that resumes its session on a new connection by
// itself, so a lost connection keeps the link and its streams.
type Resumer interface {
	// Reconnect drops the connection so the link connects again now.
	Reconnect()
	// Down is how long the link has had no connection, or zero.
	Down() time.Duration
}

func resumerOf(m linkStreams) Resumer {
	if s, ok := m.(streamLinks); ok {
		if r, ok := s.StreamLink.(Resumer); ok {
			return r
		}
	}
	return nil
}

type sleepWatch struct{ last time.Time }

func newSleepWatch() *sleepWatch { return &sleepWatch{last: time.Now()} }

func (w *sleepWatch) slept() bool {
	now := time.Now()
	mono := now.Sub(w.last)
	wall := now.Round(0).Sub(w.last.Round(0))
	w.last = now
	return wall-mono > sleepJump
}

var heartbeatOrigin = time.Now()

func heartbeatTick() int64 {
	return int64(time.Since(heartbeatOrigin)) + 1
}

func (m *mux) readSince(start int64) bool {
	return m.blocked.Load() > 0 || m.lastRead.Load() > start
}

func (m *mux) quietCheckIn(interval time.Duration) time.Duration {
	if m.blocked.Load() > 0 {
		return interval
	}
	last := m.lastRead.Load()
	if last == 0 {
		return 0
	}
	left := interval - time.Duration(heartbeatTick()-last)
	if left <= 0 {
		return 0
	}
	return max(left, time.Second)
}

// CheckInput asks an SSH link to check a write that receives no traffic back.
// A busy link and a TRP link need no extra ping.
func (m *Manager) CheckInput(host string) {
	l := m.link(host)
	if l == nil {
		return
	}
	l.mu.Lock()
	carrier, ok := l.mux.(*mux)
	l.mu.Unlock()
	if !ok {
		return
	}
	start := heartbeatTick()
	time.AfterFunc(time.Second, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.mux != carrier || l.status != StatusUp || l.viewProbe || carrier.readSince(start) {
			return
		}
		l.inputProbe, l.viewProbe = true, true
		poke(l.probe)
	})
}

func (l *link) takeProbes() (view, retry bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.probe:
	default:
	}
	view, retry = l.viewProbe, l.retryProbe
	l.viewProbe, l.retryProbe, l.inputProbe = false, false, false
	return view, retry
}

func (l *link) heartbeat(ctx context.Context, m linkStreams, closed <-chan struct{}, tearDown func(), slept func() bool) {
	var p pinger
	defer p.close()
	t := time.NewTimer(l.opts.Heartbeat)
	defer t.Stop()
	misses := 0
	var firstProbe int64
	res := resumerOf(m)
	shownDown := false
	for {
		asked := false
		select {
		case <-ctx.Done():
			return
		case <-closed:
			return
		case <-m.Done():
			return
		case <-t.C:
		case <-l.probe:
			asked = true
			t.Stop()
		}
		woke := slept()
		if !asked && !woke && misses == 0 && !l.loadStale() {
			if next := m.quietCheckIn(l.opts.Heartbeat); next > 0 {
				t.Reset(next)
				continue
			}
		}
		start := heartbeatTick()
		traffic := streamActivity(m)
		timeout := l.opts.HeartbeatTimeout
		if woke && res != nil {
			timeout = min(timeout, 2*time.Second)
		}
		if asked {
			l.mu.Lock()
			if l.inputProbe {
				timeout = min(timeout, 2*time.Second)
			}
			l.mu.Unlock()
		}
		a := p.ping(ctx, m, timeout)
		select {
		case <-ctx.Done():
			return
		case <-closed:
			return
		case <-m.Done():
			return
		default:
		}
		view, retry := l.takeProbes()
		ok := a.ok
		l.noteHello(a.load, a.rtt)
		l.noteVersion(a.version)
		if ok {
			l.noteMailHeld(a.held)
			l.noteGroups(a.groups)
		}
		if ok || m.readSince(start) || ((view || woke) && streamActivity(m) != traffic) {
			misses = 0
			if shownDown {
				shownDown = false
				l.logf("host %s: the link resumed its session.", l.host.Name)
				l.set(StatusUp, "The host is answering.", "")
			}
			t.Reset(l.opts.Heartbeat)
			continue
		}
		if misses == 0 {
			firstProbe = start
		}
		misses++
		if view && !shownDown {
			shownDown = true
			l.set(StatusReconnecting, "The host does not answer. tuios is connecting again and keeps the open work.", "")
		}
		forced := woke || retry || (asked && !view)
		if !forced && misses < heartbeatMisses {
			t.Reset(heartbeatRetry)
			continue
		}
		if res != nil {
			if down := res.Down(); down < resumeGrace {
				if down == 0 {
					l.logf("host %s: a ping got no answer, so the link connects again and resumes its session.", l.host.Name)
					res.Reconnect()
				}
				silent := misses >= heartbeatMisses && time.Duration(heartbeatTick()-firstProbe) >= quietDown
				if !shownDown && (down >= quietDown || silent) {
					shownDown = true
					l.set(StatusReconnecting, "The host does not answer. tuios is connecting again and keeps the open work.", "")
				}
				misses = 0
				t.Reset(heartbeatRetry)
				continue
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-closed:
			return
		case <-m.Done():
			return
		default:
		}
		reason := lossSilent
		if woke {
			reason = "The computer woke from sleep and the host did not answer. tuios is connecting again."
		}
		l.mu.Lock()
		l.lossNote = reason
		l.fresh = true
		l.mu.Unlock()
		l.logf("host %s: %d pings in a row got no answer, so the link is dialed again (after a sleep: %v, asked for: %v).", l.host.Name, misses, woke, asked)
		tearDown()
		return
	}
}

type pinger struct {
	mu sync.Mutex
	c  *caller
}

type pingAnswer struct {
	ok      bool
	load    *Load
	version string
	rtt     time.Duration
	held    MailHeld
	groups  []string
}

func (p *pinger) ping(ctx context.Context, m linkStreams, timeout time.Duration) pingAnswer {
	done := make(chan pingAnswer, 1)
	go func() { done <- p.ask(ctx, m, timeout) }()
	t := time.NewTimer(timeout + time.Second)
	defer t.Stop()
	select {
	case a := <-done:
		return a
	case <-t.C:
		return pingAnswer{}
	}
}

func (p *pinger) ask(ctx context.Context, m linkStreams, timeout time.Duration) pingAnswer {
	if !p.mu.TryLock() {
		return pingAnswer{}
	}
	defer p.mu.Unlock()
	if p.c == nil {
		s, err := m.openStream(0, StreamOpen{})
		if err != nil {
			return pingAnswer{}
		}
		p.c = newCaller(s)
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	at := time.Now()
	raw, err := p.c.call(callCtx, "hello", nil, nil)
	var remote *RemoteError
	if err != nil && !errors.As(err, &remote) {
		_ = p.c.rw.Close()
		p.c = nil
		return pingAnswer{}
	}
	a := pingAnswer{ok: true, rtt: time.Since(at)}
	var shake struct {
		Load    *Load    `json:"load"`
		Version string   `json:"daemon_version"`
		Held    MailHeld `json:"mail_waiting"`
		Groups  []string `json:"groups_missing"`
	}
	if err == nil && jsonx.Unmarshal(raw, &shake) == nil {
		a.load, a.version = shake.Load, shake.Version
		a.held = shake.Held.bounded()
		a.groups = shake.Groups
	}
	return a
}

func (p *pinger) close() {
	if !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	if p.c != nil {
		_ = p.c.rw.Close()
		p.c = nil
	}
}
