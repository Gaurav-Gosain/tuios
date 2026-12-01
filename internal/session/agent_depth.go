package session

import "strconv"

func (d *Daemon) setAgentMaxDepth(n int) {
	d.agentMaxDepth.Store(int32(min(max(n, 0), agentLinkMaxDepth)))
}

func windowChainDepth(w WindowState) int {
	depth := w.ChainDepth
	if w.AgentLink != nil {
		depth = max(depth, w.AgentLink.Depth)
	}
	return depth
}

func (d *Daemon) paneChainDepth(window string) int {
	sess := d.sessionHoldingWindow(window)
	if sess == nil {
		return 0
	}
	w, ok := findWindowState(sess.GetState(), window)
	if !ok {
		return 0
	}
	return windowChainDepth(w)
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
	limit := int(d.agentMaxDepth.Load())
	if limit <= 0 {
		return nil
	}
	depth := d.startDepth(cs, parent)
	if depth <= limit {
		return nil
	}
	LogBasic("Refused %s: the new pane would be at depth %d, and agents.max_depth is %d", verb, depth, limit)
	return hintedVerbError(ErrVerbForbidden, verb+" is refused: the new agent would be at depth "+strconv.Itoa(depth)+
		", and agents.max_depth is "+strconv.Itoa(limit), &VerbHint{
		Detail: "The person set agents.max_depth in config.toml, and this start would go deeper. Nothing was started. " +
			"Do the work in this pane, or tell the agent that started you what you need.",
	})
}
