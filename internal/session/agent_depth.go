package session

func (d *Daemon) setAgentMaxDepth(n int) {
	d.agentMaxDepth.Store(int32(min(max(n, 0), agentLinkMaxDepth)))
}

func (d *Daemon) reloadAgentMaxDepth(n int, byPerson bool) {
	cur := int(d.agentMaxDepth.Load())
	waits := !byPerson && deeper(n, cur)
	d.depthWaiting.Store(waits)
	if waits {
		logPrintf("agents.max_depth = %d in the file lets agents go deeper than before. The limit stays %d. The change waits for tuios config apply from outside tuios, or a daemon restart.", n, cur)
		return
	}
	d.setAgentMaxDepth(n)
}

func windowChainDepth(w WindowState) int {
	depth := w.ChainDepth
	if w.AgentLink != nil {
		depth = max(depth, w.AgentLink.Depth)
	}
	return depth
}

func (d *Daemon) paneChainDepth(window string) int {
	w, ok := d.windowOf(window)
	if !ok {
		return 0
	}
	return windowChainDepth(*w)
}

func (d *Daemon) callerChainDepth(cs *connState) int {
	ref := d.callerPaneRef(cs)
	if ref == nil {
		return 0
	}
	return d.paneChainDepth(ref.Window)
}

func (d *Daemon) startDepth(cs *connState, parent *agentParent) int {
	depth := d.callerChainDepth(cs) + 1
	if parent != nil {
		depth = max(depth, parent.chainDepth)
	}
	return depth
}

func (d *Daemon) depthRefusal(cs *connState, verb string, parent *agentParent) *verbError {
	return d.depthLimit(d.startDepth(cs, parent), verb)
}
