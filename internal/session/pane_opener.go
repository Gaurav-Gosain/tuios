package session

import (
	"cmp"
	"errors"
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
	openedBy  string
	agent     bool
	person    bool
	vouched   bool
	auth      *paneAuth
	grants    *atomic.Pointer[Grants]
	parents   []string
	card      string
	under     HeldUnder
	limit     *AgentStart
	holds     *childLimit
	again     *WindowState
}

func (d *Daemon) openerOf(cs *connState) *paneOpener {
	o := &paneOpener{person: true}
	if cs == nil {
		return o
	}
	if cs.startHolds != nil {
		o.limit, o.holds = cs.startLimit, cs.startHolds
	}
	if f := cs.taskFrom; f != nil {
		o.person, o.agent, o.depth, o.openedBy, o.card = false, f.Agent, f.Depth, f.Window, cs.taskCard
		o.parents, o.under = []string{f.Window}, f.Under.value()
		o.under.join(HeldUnder{Most: append([]string{}, f.Grants...)})
		return o
	}
	o.person = !cs.viaLink && !cs.paneOnly && !d.connFromPane(cs)
	if cs.viaLink {
		o.vouched = cs.linkHuman
		o.under.Links = []OverLink{cs.overLink()}
	}
	if l, agent := cs.linkCaller(); agent {
		o.linkLead, o.depth, o.agent = &l, 1, true
	}
	pa := d.paneAuthority(cs)
	if pa == nil {
		return o
	}
	o.agent, o.person = o.agent || d.callerActsAsAgent(cs), false
	o.creator, o.auth, o.grants = pa.window, pa, d.manager.grants.held(pa.window)
	if pa.inPane() && !pa.hosted {
		o.openedBy, o.parents = pa.window, []string{pa.window}
	}
	if l, from, ok := d.callerLimit(cs, pa); ok && cs.startHolds == nil {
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

func (d *Daemon) openerAgain(old WindowState) *paneOpener {
	return &paneOpener{
		startedBy: old.StartedBy, link: old.AgentLink, linkLead: old.LinkLead, depth: old.ChainDepth, openedBy: old.OpenedBy,
		creator: d.creatorOf(old.ID), parents: parentsOf(old, d.creatorOf(old.ID)), under: old.Under.value(), again: &old, limit: old.OpenerLimit,
	}
}

func (d *Daemon) openerUnder(o *paneOpener, p *agentParent) *paneOpener {
	if p == nil {
		return o
	}
	child, ref, link := *o, p.ref, p.link
	child.startedBy, child.link, child.linkLead, child.depth = &ref, &link, nil, max(o.depth, p.chainDepth)
	if !slices.Contains(o.parents, ref.Window) {
		child.parents = append(slices.Clone(o.parents), ref.Window)
	}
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
	w.StartedBy, w.AgentLink, w.ChainDepth, w.LinkLead, w.OpenedBy = o.startedBy, o.link, o.depth, o.linkLead, o.openedBy
}

func (d *Daemon) openerExtra(o *paneOpener) Grants {
	if o.grants == nil {
		return 0
	}
	return d.manager.grants.extraOf(o.auth.window).grants
}

func (d *Daemon) openerNow(o *paneOpener, extra Grants) *paneAuth {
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
		pa.grants = own | extra&table.extraSaved(pa.window)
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

func (o *paneOpener) caps(rules paneRules, pa *paneAuth) []Grants {
	switch {
	case o.card != "", o.person, o.vouched, o.again != nil:
		return nil
	case pa != nil:
		return []Grants{pa.own()}
	case o.agent:
		return []Grants{rules.child}
	}
	return []Grants{rules.pane}
}

func (d *Daemon) beginBirth(o *paneOpener, window string) {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	n := &standing{window: window, parents: o.parents, under: o.under, held: d.manager.grants.defaults()}
	known := d.knownLocked()
	if was := known[window]; was != nil {
		n.under.join(was.under)
	}
	if c := known[o.card]; c != nil {
		n.under.join(c.under)
		n.under.join(HeldUnder{Most: grantNamesPtr(&c.held)})
	}
	known[window] = n
	d.births.begin(window)
}

type birthPlace struct {
	dir, folder string
	extra       Grants
}

func (d *Daemon) bearPane(o *paneOpener, sess *Session, opts *NewWindowOptions, ptyID string, at birthPlace) error {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	pa, table := d.openerNow(o, at.extra), d.manager.grants
	limited := pa != nil && !pa.grants.Has(GrantAdmin)
	if opts.startsAgent && o.again == nil {
		if verr := d.depthLimit(o.depth, opts.verb); verr != nil {
			return verr
		}
	}
	if opts.Host != "" {
		return nil
	}
	if limited && at.dir != "" && (at.folder == "" || !pathUnder(at.dir, at.folder)) {
		return d.outsideFolder(pa, opts.verb, at.dir, at.folder)
	}
	rules, born := table.rules(), d.knownLocked()[opts.id]
	if o.again != nil {
		was, w, _ := d.standingAgain(sess, *o.again)
		opts.Grants, opts.grantsBy, born.person = nil, w.GrantsBy, grantsStay(w.GrantsBy)
		if was.explicit {
			opts.Grants = &was.held
		}
		born.under.join(was.under)
	}
	above := d.capsOver(born)
	ask := birthAsk{asked: opts.Grants, agent: opts.startsAgent, byAgent: o.agent}
	if e, ok := table.lookup(opts.id); ok && e.grants != nil {
		ask.asked = e.grants
	}
	ask.caps = o.caps(rules, pa)
	if born.person {
		ask.byAgent = false
	} else if o.person && ask.asked != nil && grantsUncovered(above, *ask.asked) {
		opts.grantsBy, born.person = grantsByPerson, true
	} else {
		ask.caps = append(ask.caps, above...)
	}
	rights := rules.rights(ask)
	opts.Grants, opts.under = rights.held, born.under.saved()
	table.add(opts.id, ptyID, sess.Name(), rights)
	born.held, born.explicit = table.base(opts.id)
	return nil
}

func (d *Daemon) startWindow(o *paneOpener, sess *Session, opts NewWindowOptions, onExit func(ptyID string)) (WindowState, error) {
	opts.opener, opts.id, opts.verb = o, cmp.Or(opts.id, uuid.NewString()), cmp.Or(opts.verb, "new-window")
	if d.rexPaneDefault(&opts) {
		prev := onExit
		onExit = func(ptyID string) {
			if prev != nil {
				prev(ptyID)
			}
			d.closeWindowOfPTY(sess, ptyID, false)
		}
	}
	opts.startsAgent = opts.startsAgent || d.childHarness(opts.Command) != ""
	placed := opts.Host == "" && !opts.madeFolder && o.auth != nil
	if placed {
		if pa := d.openerNow(o, d.openerExtra(o)); !pa.grants.Has(GrantAdmin) {
			bound, verr := d.folderBound(pa, opts.verb, opts.Cwd)
			if verr != nil {
				return WindowState{}, verr
			}
			opts.Bounded, opts.Bound = true, bound
		}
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
	opts.bear = func(opts *NewWindowOptions, ptyID, dir string) error {
		at := birthPlace{extra: d.openerExtra(o)}
		if placed && dir != "" {
			at.dir, at.folder = realPath(dir), d.paneFolder(o.auth)
		}
		return d.bearPane(o, sess, opts, ptyID, at)
	}
	if o.creator != "" {
		d.paneCreators.Store(opts.id, o.creator)
	}
	d.beginBirth(o, opts.id)
	defer d.births.end(opts.id)
	win, err := sess.AddDaemonWindowWith(opts, onExit)
	if err != nil {
		d.paneCreators.Delete(opts.id)
		d.settleSoon()
		return win, err
	}
	d.settle()
	if opts.Host == "" {
		if now, ok := findWindowState(sess.GetState(), opts.id); ok {
			win = now
		}
	}
	if o.linkLead != nil && o.linkLead.Stated {
		d.askLinkLead(*o.linkLead)
	}
	return win, nil
}

func (d *Daemon) startBarePTY(cs *connState, sess *Session, window string, width, height int, onExit func(ptyID string)) (*PTY, error) {
	o := d.openerOf(cs)
	if o.auth != nil || o.agent || !cs.viaLink && !o.person {
		return nil, errBarePTY
	}
	opts := NewWindowOptions{id: window, verb: "create-pty", Grants: sess.recordedGrants(window)}
	d.beginBirth(o, window)
	defer d.births.end(window)
	return sess.createPTY(width, height, ptySpawn{windowID: window, onExit: onExit, bear: func(ptyID, _ string) error {
		return d.bearPane(o, sess, &opts, ptyID, birthPlace{})
	}})
}

var errBarePTY = errors.New("a pane cannot start a process that has no window. Use tuios new-window")

const birthWait = 2 * time.Second

type paneBirth struct {
	done chan struct{}
	late bool
}

type paneBirths struct {
	mu   sync.Mutex
	open map[string]*paneBirth
}

func (b *paneBirths) begin(window string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open == nil {
		b.open = make(map[string]*paneBirth)
	}
	b.open[window] = &paneBirth{done: make(chan struct{})}
}

func (b *paneBirths) end(window string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if birth := b.open[window]; birth != nil {
		close(birth.done)
		delete(b.open, window)
	}
}

func (b *paneBirths) has(window string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.open[window] != nil
}

func (b *paneBirths) wait() (known bool) {
	b.mu.Lock()
	open := slices.Collect(maps.Values(b.open))
	b.mu.Unlock()
	if len(open) == 0 {
		return true
	}
	limit := time.NewTimer(birthWait)
	defer limit.Stop()
	known = true
	for _, birth := range open {
		b.mu.Lock()
		late := birth.late
		b.mu.Unlock()
		if late {
			known = false
			continue
		}
		select {
		case <-birth.done:
		case <-limit.C:
			b.mu.Lock()
			for _, slow := range open {
				slow.late = true
			}
			b.mu.Unlock()
			return false
		}
	}
	return known
}

func (d *Daemon) inUnknownPane(cs *connState) bool {
	window := d.peerPane(cs).window
	if window == "" {
		return d.connFromPane(cs)
	}
	return d.births.has(window)
}

func grantsUncovered(above []Grants, want Grants) bool {
	for _, g := range above {
		if !g.Covers(want) {
			return true
		}
	}
	return false
}
