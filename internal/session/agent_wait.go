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

func (q *agentQueues) draftWait(window string) *AgentWait {
	q.mu.Lock()
	defer q.mu.Unlock()
	if pq := q.panes[window]; pq != nil && pq.draftSince != 0 {
		return draftWaitSince(pq.draftSince)
	}
	return nil
}

func (d *Daemon) mailDraftWait(sess *Session, window string) *AgentWait {
	if !d.mailWake.on.Load() || window == "" || window == AgentInboxHuman {
		return nil
	}
	if wait := d.queue.draftWait(window); wait != nil {
		return wait
	}
	w, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok || !d.agentReady(w, fanReadyStates) {
		return nil
	}
	if g := d.readDraftGate(sess, w); !g.known || !g.draft || g.own {
		return nil
	}
	sum, _ := d.agents.unannounced(sess.ID, window)
	if sum.firstNewAt == 0 {
		return nil
	}
	return draftWaitSince(sum.firstNewAt)
}
