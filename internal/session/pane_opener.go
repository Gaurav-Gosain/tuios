package session

import "cmp"

type paneOpener struct {
	startedBy *PaneRef
	link      *AgentLink
	depth     int
	creator   string
	limit     *AgentStart
	holds     *childLimit
	linkLead  *LinkLead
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
	o.creator = pa.window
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

func (o *paneOpener) under(p *agentParent) *paneOpener {
	if p == nil {
		return o
	}
	ref, link := p.ref, p.link
	return &paneOpener{startedBy: &ref, link: &link, depth: p.chainDepth, creator: o.creator, limit: o.limit, holds: o.holds}
}

func (o *paneOpener) toldBy(claim *LinkLead, person bool) {
	if claim == nil || o.link != nil {
		return
	}
	if o.linkLead == nil {
		if person {
			return
		}
		o.linkLead, o.depth = claim, max(o.depth, 1)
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

func (d *Daemon) startWindow(o *paneOpener, sess *Session, opts NewWindowOptions, onExit func(ptyID string)) (WindowState, error) {
	opts.opener = o
	if opts.Host == "" {
		argv, err := d.checkStart(o, cmp.Or(opts.verb, "new-window"), "", opts.Command, opts.Env)
		if err != nil {
			return WindowState{}, err
		}
		opts.Command = argv
	}
	if opts.agentStart == nil {
		opts.agentStart = d.agentStartOf(opts.Command, opts.Env)
	}
	win, err := sess.AddDaemonWindowWith(opts, onExit)
	if err == nil && o != nil && o.creator != "" {
		d.paneCreators.Store(win.ID, o.creator)
	}
	if err == nil && o != nil && o.linkLead != nil && o.linkLead.Stated {
		d.askLinkLead(*o.linkLead)
	}
	return win, err
}
