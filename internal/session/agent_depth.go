package session

func clampMaxDepth(n int) int { return min(max(n, 0), agentLinkMaxDepth) }

func (d *Daemon) setAgentMaxDepth(n int) { d.agentMaxDepth.Store(int32(clampMaxDepth(n))) }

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
