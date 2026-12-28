package session

import "time"

// AgentWait reports a delivery delay without disclosing the draft.
type AgentWait struct {
	Code  string `json:"code"`
	Since int64  `json:"since"`
}

func draftWaitSince(ns int64) *AgentWait {
	return &AgentWait{Code: "prompt_box_text", Since: ns / int64(time.Millisecond)}
}

func (q *agentQueues) deliveryWait(window string) *AgentWait {
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[window]
	if pq != nil && pq.draftSince != 0 {
		return draftWaitSince(pq.draftSince)
	}
	if e := pq.smallWait(); e != nil {
		return &AgentWait{Code: "pane_too_small", Since: e.waitAt.UnixMilli()}
	}
	return nil
}

func (d *Daemon) mailDeliveryWait(sess *Session, window string) *AgentWait {
	if !d.mailWake.on.Load() || window == "" || window == AgentInboxHuman {
		return nil
	}
	if wait := d.queue.deliveryWait(window); wait != nil {
		return wait
	}
	w, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok || !d.agentReady(w, fanReadyStates) {
		return nil
	}
	sum, _ := d.agents.unannounced(sess.ID, window)
	if sum.firstNewAt == 0 {
		return nil
	}
	if g := d.readDraftGate(sess, w); g.known && g.draft && !g.own {
		return draftWaitSince(sum.firstNewAt)
	}
	if why, _ := d.agentInput(sess, window, inputMail); paneTooSmall(why) {
		return &AgentWait{Code: "pane_too_small", Since: sum.firstNewAt / int64(time.Millisecond)}
	}
	return nil
}
