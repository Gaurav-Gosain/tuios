package session

type paneOpener struct {
	startedBy *PaneRef
	link      *AgentLink
	depth     int
	byPerson  bool
	creator   string
}

func (d *Daemon) openerOf(cs *connState) *paneOpener {
	o := &paneOpener{}
	if cs == nil {
		return o
	}
	pa := d.paneAuthority(cs)
	if pa == nil {
		o.byPerson = (cs.peerPID > 0 || cs.linkHuman) && d.mayActAsHuman(cs) && !cs.steered.Load()
		return o
	}
	o.creator = pa.window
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
	return &paneOpener{startedBy: &ref, link: &link, depth: p.chainDepth, creator: o.creator}
}

func (o *paneOpener) mark(w *WindowState) {
	if o == nil || o.startedBy != nil && o.startedBy.Window == w.ID {
		return
	}
	w.StartedBy, w.AgentLink, w.ChainDepth, w.ByPerson = o.startedBy, o.link, o.depth, o.byPerson
}

func (d *Daemon) startWindow(o *paneOpener, sess *Session, opts NewWindowOptions, onExit func(ptyID string)) (WindowState, error) {
	opts.opener = o
	win, err := sess.AddDaemonWindowWith(opts, onExit)
	if err == nil && o != nil && o.creator != "" {
		d.paneCreators.Store(win.ID, o.creator)
	}
	return win, err
}

func (d *Daemon) steerClient(cs, tui *connState) {
	if cs != tui && tui != nil && !d.openerOf(cs).byPerson {
		tui.steered.Store(true)
	}
}
