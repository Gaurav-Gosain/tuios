package session

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type paneOpener struct {
	startedBy *PaneRef
	link      *AgentLink
	linkLead  *LinkLead
	depth     int
	creator   string
	limit     *AgentStart
	holds     *childLimit
	agent     bool
	auth      *paneAuth
	grants    *atomic.Pointer[Grants]
}

func (d *Daemon) openerOf(cs *connState) *paneOpener {
	o := &paneOpener{}
	if cs == nil {
		return o
	}
	if cs.startHolds != nil {
		o.limit, o.holds = cs.startLimit, cs.startHolds
		return o
	}
	if l, agent := cs.linkCaller(); agent {
		o.linkLead, o.depth = &l, 1
	}
	pa := d.paneAuthority(cs)
	if pa == nil {
		return o
	}
	o.creator, o.auth, o.grants = pa.window, pa, d.manager.grants.held(pa.window)
	if l, from, ok := d.callerLimit(cs, pa); ok {
		o.limit = &l
		if pa.inPane() {
			o.holds = &childLimit{AgentStart: l, from: from, window: pa.window}
		}
	}
	if ref := d.callerPaneRef(cs); ref != nil {
		o.startedBy, o.depth = ref, d.paneChainDepth(ref.Window)+1
	}
	return o
}

func (d *Daemon) agentOpenerOf(cs *connState) *paneOpener {
	o := d.openerOf(cs)
	o.agent = d.callerActsAsAgent(cs)
	return o
}

func (o *paneOpener) under(p *agentParent) *paneOpener {
	if p == nil {
		return o
	}
	child, ref, link := *o, p.ref, p.link
	child.startedBy, child.link, child.linkLead, child.depth = &ref, &link, nil, max(o.depth, p.chainDepth)
	return &child
}

func (o *paneOpener) toldBy(claim *LinkLead, person bool) {
	if claim == nil || o.link != nil {
		return
	}
	if o.linkLead == nil {
		if person {
			return
		}
		o.linkLead, o.depth, o.agent = claim, max(o.depth, 1), true
		return
	}
	stated := *o.linkLead
	stated.Session, stated.As, stated.News = claim.Session, claim.As, claim.News
	o.linkLead = &stated
}

func (o *paneOpener) mark(w *WindowState) {
	if o == nil {
		return
	}
	w.OpenerLimit = o.limit
	if o.startedBy != nil && o.startedBy.Window == w.ID {
		return
	}
	w.StartedBy, w.AgentLink, w.ChainDepth, w.LinkLead = o.startedBy, o.link, o.depth, o.linkLead
}

func (d *Daemon) openerNow(o *paneOpener) *paneAuth {
	if o.auth == nil {
		return nil
	}
	pa, table := *o.auth, d.manager.grants
	switch {
	case o.grants != nil:
		own := table.defaults()
		if g := o.grants.Load(); g != nil {
			own = *g
		}
		pa.grants = own | table.extraOf(pa.window).grants
		pa.extra = pa.grants &^ own
	case pa.via != viaToken && pa.plugin == "":
		pa.grants = pa.grants.expand() & table.defaults().expand()
	}
	return &pa
}

func (d *Daemon) depthLimit(depth int, verb string) *verbError {
	limit := int(d.agentMaxDepth.Load())
	if limit <= 0 || depth <= limit {
		return nil
	}
	LogBasic("Refused %s: the new pane would be at depth %d, and agents.max_depth is %d", verb, depth, limit)
	return hintedVerbError(ErrVerbForbidden, verb+" is refused: the new pane would be at depth "+strconv.Itoa(depth)+
		", and agents.max_depth is "+strconv.Itoa(limit), &VerbHint{
		Detail: "The person set agents.max_depth in config.toml, and this start would go deeper. Nothing was started. " +
			"Do the work in this pane, or tell the agent that started you what you need.",
	})
}

func (d *Daemon) bearPane(o *paneOpener, sess *Session, opts *NewWindowOptions, ptyID, dir string) error {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	pa, table := d.openerNow(o), d.manager.grants
	limited := pa != nil && !pa.grants.Has(GrantAdmin)
	if limited || opts.startsAgent {
		if verr := d.depthLimit(o.depth, opts.verb); verr != nil {
			return verr
		}
	}
	if opts.Host != "" {
		return nil
	}
	if limited && !opts.madeFolder && dir != "" {
		if _, verr := d.folderBound(pa, opts.verb, dir); verr != nil {
			return verr
		}
	}
	if opts.Grants == nil && opts.limitAgent && o.agent && table.limitsAgentChildren() {
		opts.Grants = new(agentChildGrants)
	}
	opts.Grants = d.childGrants(pa, opts.Grants)
	d.births.begin(opts.id)
	table.add(opts.id, ptyID, sess.Name(), opts.Grants)
	return nil
}

func (d *Daemon) childGrants(pa *paneAuth, want *Grants) *Grants {
	if pa == nil {
		return want
	}
	if want == nil {
		return d.clampDefaultGrants(pa)
	}
	if own := pa.own(); !own.Covers(*want) {
		return new(want.expand() & own.expand())
	}
	return want
}

func (d *Daemon) startWindow(o *paneOpener, sess *Session, opts NewWindowOptions, onExit func(ptyID string)) (WindowState, error) {
	opts.opener, opts.id, opts.verb = o, cmp.Or(opts.id, uuid.NewString()), cmp.Or(opts.verb, "new-window")
	if pa := d.openerNow(o); opts.Host == "" && !opts.madeFolder && pa != nil && !pa.grants.Has(GrantAdmin) {
		bound, verr := d.folderBound(pa, opts.verb, opts.Cwd)
		if verr != nil {
			return WindowState{}, verr
		}
		opts.Bounded, opts.Bound = true, bound
	}
	if opts.Host == "" {
		argv, err := d.checkStart(o, opts.verb, "", opts.Command, opts.Env)
		if err != nil {
			return WindowState{}, err
		}
		opts.Command = argv
	}
	if opts.agentStart == nil {
		opts.agentStart = d.agentStartOf(opts.Command, opts.Env)
	}
	opts.bear = func(opts *NewWindowOptions, ptyID, dir string) error { return d.bearPane(o, sess, opts, ptyID, dir) }
	defer d.births.end(opts.id)
	if o.creator != "" {
		d.paneCreators.Store(opts.id, o.creator)
	}
	win, err := sess.AddDaemonWindowWith(opts, onExit)
	if err != nil {
		d.paneCreators.Delete(opts.id)
	} else if o.linkLead != nil && o.linkLead.Stated {
		d.askLinkLead(*o.linkLead)
	}
	return win, err
}

const birthWait = 5 * time.Second

type paneBirths struct {
	mu   sync.Mutex
	open map[string]chan struct{}
}

func (b *paneBirths) begin(window string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open == nil {
		b.open = make(map[string]chan struct{})
	}
	b.open[window] = make(chan struct{})
}

func (b *paneBirths) end(window string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if done := b.open[window]; done != nil {
		close(done)
		delete(b.open, window)
	}
}

func (b *paneBirths) wait() bool {
	b.mu.Lock()
	open := slices.Collect(maps.Values(b.open))
	b.mu.Unlock()
	if len(open) == 0 {
		return true
	}
	late := time.NewTimer(birthWait)
	defer late.Stop()
	for _, done := range open {
		select {
		case <-done:
		case <-late.C:
			return false
		}
	}
	return true
}
