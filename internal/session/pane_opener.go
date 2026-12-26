package session

type paneOpener struct {
	startedBy *PaneRef
	link      *AgentLink
	far       *LinkLead
	depth     int
	creator   string
	limit     *AgentStart
}

func (d *Daemon) openerOf(cs *connState) *paneOpener {
	o := &paneOpener{}
	pa := d.paneAuthority(cs)
	if pa == nil {
		return o
	}
	o.creator = pa.window
	if l, _, ok := d.callerLimit(cs, pa); ok {
		o.limit = &l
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
	return &paneOpener{startedBy: &ref, link: &link, depth: p.chainDepth, creator: o.creator, limit: o.limit}
}

func (o *paneOpener) mark(w *WindowState) {
	if o == nil {
		return
	}
	w.OpenerLimit = o.limit
	if o.startedBy != nil && o.startedBy.Window == w.ID {
		return
	}
	w.StartedBy, w.AgentLink, w.ChainDepth, w.LinkLead = o.startedBy, o.link, o.depth, o.far
}

func (d *Daemon) startWindow(o *paneOpener, sess *Session, opts NewWindowOptions, onExit func(ptyID string)) (WindowState, error) {
	opts.opener = o
	if opts.agentStart == nil {
		opts.agentStart = d.agentStartOf(opts.Command, opts.Env)
	}
	win, err := sess.AddDaemonWindowWith(opts, onExit)
	if err == nil && o != nil && o.creator != "" {
		d.paneCreators.Store(win.ID, o.creator)
	}
	return win, err
}
