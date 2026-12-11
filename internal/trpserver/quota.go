package trpserver

import (
	"errors"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// Limits caps what one SSH key may hold on the server. Over SSH, sshd
// MaxSessions and MaxStartups hold a key in the same way. A zero field takes
// its default.
type Limits struct {
	// MaxSessions is the most sessions a key may hold, live or waiting for a
	// resume. A new session over it ends the oldest waiting one, or is
	// refused when every one is live.
	MaxSessions int
	// MaxVerbs is the most verbs a key may run at the same time.
	MaxVerbs int
	// MaxDaemonConns is the most connections to the daemon a key may hold:
	// verbs, events, attaches and daemon streams.
	MaxDaemonConns int
	// MaxAttaches is the most attaches a key may hold over all its sessions.
	MaxAttaches int
	// AttachMemory is the most bytes the attaches of a key may keep for the
	// client: output not yet acknowledged and the pane rings for a resume.
	AttachMemory int
}

// Default limits for one key.
const (
	DefaultMaxSessions    = 8
	DefaultMaxVerbs       = 64
	DefaultMaxDaemonConns = 64
	DefaultMaxAttaches    = 16
	DefaultAttachMemory   = 256 << 20
)

func (l Limits) withDefaults() Limits {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&l.MaxSessions, DefaultMaxSessions)
	def(&l.MaxVerbs, DefaultMaxVerbs)
	def(&l.MaxDaemonConns, DefaultMaxDaemonConns)
	def(&l.MaxAttaches, DefaultMaxAttaches)
	def(&l.AttachMemory, DefaultAttachMemory)
	return l
}

var (
	errTooManySessions = errors.New("this key holds too many sessions on the server. Close a tuios connect of this key, then try again")
	errTooManyVerbs    = errors.New("this key runs too many verbs at the same time. Wait for a reply, then send the verb again")
	errTooManyConns    = errors.New("this key holds too many connections to the daemon. Close an attach or an events stream, then try again")
	errTooManyAttaches = errors.New("this key holds too many attaches. Close one, then try again")
	errSessionGone     = errors.New("the server ended the session while the client resumed it. Connect again for a new session")
)

type quota struct {
	lim    Limits
	memory *trplink.Budget

	mu       sync.Mutex
	verbs    int
	conns    int
	attaches int
	pools    map[*verbPool]bool
}

func newQuota(lim Limits) *quota {
	return &quota{lim: lim, memory: trplink.NewBudget(lim.AttachMemory), pools: map[*verbPool]bool{}}
}

func (q *quota) takeVerb() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.verbs >= q.lim.MaxVerbs {
		return false
	}
	q.verbs++
	return true
}

func (q *quota) giveVerb() {
	q.mu.Lock()
	q.verbs--
	q.mu.Unlock()
}

func (q *quota) takeConn() bool {
	q.mu.Lock()
	if q.conns < q.lim.MaxDaemonConns {
		q.conns++
		q.mu.Unlock()
		return true
	}
	pools := make([]*verbPool, 0, len(q.pools))
	for p := range q.pools {
		pools = append(pools, p)
	}
	q.mu.Unlock()
	for _, p := range pools {
		p.dropIdle()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.conns < q.lim.MaxDaemonConns {
		q.conns++
		return true
	}
	return false
}

func (q *quota) giveConn() {
	q.mu.Lock()
	q.conns--
	q.mu.Unlock()
}

func (q *quota) takeAttach() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.attaches >= q.lim.MaxAttaches {
		return false
	}
	q.attaches++
	return true
}

func (q *quota) giveAttach() {
	q.mu.Lock()
	q.attaches--
	q.mu.Unlock()
}

func (q *quota) addPool(p *verbPool) {
	q.mu.Lock()
	q.pools[p] = true
	q.mu.Unlock()
}

func (q *quota) removePool(p *verbPool) {
	q.mu.Lock()
	delete(q.pools, p)
	q.mu.Unlock()
}
