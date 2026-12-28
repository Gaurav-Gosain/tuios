package session

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func (d *Daemon) attentionLive(sessionName, window string) bool {
	sess := d.manager.GetSession(sessionName)
	if sess == nil {
		return false
	}
	if window == "" {
		return true
	}
	_, ok := findWindowState(sess.GetState(), window)
	return ok
}

func (d *Daemon) attentionWaiting(sessionName, window string) bool {
	sess := d.manager.GetSession(sessionName)
	if sess == nil {
		return false
	}
	w, ok := findWindowState(sess.GetState(), window)
	return ok && w.AgentState == AgentStateNeedsInput
}

func (d *Daemon) verbListAttention(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session        string   `json:"session"`
		Kinds          []string `json:"kinds"`
		Host           string   `json:"host"`
		Select         string   `json:"select"`
		IncludeSnoozed bool     `json:"include_snoozed"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	var sel *Selector
	if p.Select != "" {
		var verr *verbError
		if sel, verr = d.parseVerbSelector(p.Select); verr != nil {
			return nil, verr
		}
	}
	if p.Host != "" && p.Host != localAttentionHost {
		if verr := d.checkHostParam(p.Host); verr != nil {
			return nil, verr
		}
	}
	q := attentionQuery{session: p.Session, host: p.Host, snoozed: p.IncludeSnoozed}
	for _, k := range p.Kinds {
		if AttentionKindRank(k) == len(AttentionKindNames) {
			return nil, hintedVerbError(ErrVerbInvalidParams, "kinds: "+echoName(k)+" is not an attention kind", &VerbHint{
				Param:     "kinds",
				Available: AttentionKindNames,
				Detail:    "An attention item is one of " + strings.Join(AttentionKindNames, ", ") + ".",
			})
		}
		if q.kinds == nil {
			q.kinds = make(map[string]bool, len(p.Kinds))
		}
		q.kinds[k] = true
	}
	items, counts, seq, warnings := d.attention.listWithWarnings(q)
	if sel != nil {
		items = d.selectAttention(items, sel)
		warnings = d.selectAttention(warnings, sel)
	}
	withParent := 0
	for _, it := range items {
		if it.WithParentUntil != 0 {
			withParent++
		}
	}
	out := map[string]any{
		"with_parent": withParent,
		"type":        "attention_list",
		"items":       items,
		"counts":      counts,
		"total":       len(items),
		"seq":         seq,
		"boot_id":     d.events.bootIdentity(),
	}
	if len(warnings) > 0 {
		out["warnings"] = warnings
	}
	if last := d.lastHumanInput(); !last.IsZero() {
		out["human_input_at"] = last.UnixNano()
	}
	if sel != nil {
		out["select"] = sel.String()
	}
	return out, nil
}

// AttentionSelectorTarget is what a selector reads from an Inbox item on its
// own. The state is the one the kind stands for: an approval or a question is a
// pane on needs_input, errored is errored and finished is done. Mail and
// resume stand for no state. group and cwd are not on an item, and the caller
// fills them in when it knows the pane.
func AttentionSelectorTarget(it AttentionItem) SelectorTarget {
	t := SelectorTarget{
		Host:    it.Host,
		Session: it.Session,
		Name:    it.Name,
		Harness: it.Harness,
	}
	if it.Parent != nil {
		t.Parent = it.Parent.Window
	}
	if it.Root != nil {
		t.Root = it.Root.Window
	}
	switch it.Kind {
	case AttentionApproval, AttentionQuestion, AttentionPlan:
		t.State, t.NeedsYou = AgentStateNeedsInput.Name(), true
	case AttentionErrored:
		t.State, t.NeedsYou = AgentStateErrored.Name(), true
	case AttentionFinished:
		t.State = AgentStateDone.Name()
	}
	return t
}

func (d *Daemon) selectAttention(items []AttentionItem, sel *Selector) []AttentionItem {
	kept := make([]AttentionItem, 0, len(items))
	for _, it := range items {
		t := AttentionSelectorTarget(it)
		if it.Host == "" {
			if sess := d.manager.GetSession(it.Session); sess != nil {
				st := sess.GetState()
				if st.Worktree != nil {
					t.Group = st.Worktree.Group
				}
				if w, ok := findWindowState(st, it.Window); ok {
					t.Cwd = w.Cwd
					if w.AgentLink != nil && w.StartedBy != nil {
						t.Parent, t.Root = w.StartedBy.Window, w.AgentLink.Root.Window
					}
				}
			}
		}
		if sel.Match(t) {
			kept = append(kept, it)
		}
	}
	return kept
}

func (d *Daemon) verbDismissAttention(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID         string `json:"id"`
		HumanNonce string `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.ID == "" {
		return nil, invalidParam("id", "id is required: pass the id list-attention printed")
	}
	shell := p.HumanNonce == "" && d.shellActsAsHuman(cs)
	if !shell && !d.humanNonceHeld(p.HumanNonce, cs) {
		return nil, verbErrParam(ErrVerbNotHuman, "dismiss-attention is for the person at an attached client", "human_nonce", "Only a client attached right now can clear the Inbox, by passing the nonce its attach reply carried, or a shell outside every pane when the daemon runs with [daemon] respond_from_shell. An agent that wants the person to stop waiting on it should change its own state, or reply to the mail.")
	}
	if _, ok := d.humanNonceFor(p.HumanNonce, d.attentionItemSession(p.ID), cs); !shell && !ok {
		return nil, nonceScopeError("dismiss-attention")
	}
	if verr := d.checkLinkDismissHeld(cs, p.ID); verr != nil {
		return nil, verr
	}
	it, ok := d.attention.dismiss(p.ID)
	if !ok && it.ID != "" {
		return nil, newVerbError(ErrVerbBusy, "TUIOS is saving the answer. Check the access list before you try again.")
	}
	if !ok {
		return nil, hintedVerbError(ErrVerbInvalidParams, "no open attention item has id "+echoName(p.ID), &VerbHint{
			Param:   "id",
			Verb:    "list-attention",
			Command: "tuios list-attention",
			Detail:  "The item may already be closed: its pane moved on, the mail was read, or someone else dismissed it.",
		})
	}
	if it.Host != "" {
		return map[string]any{
			"type":      "attention_dismissed",
			"id":        it.ID,
			"kind":      it.Kind,
			"session":   it.Session,
			"host":      it.Host,
			"dismissed": true,
		}, nil
	}
	if it.Kind == AttentionOutbox {
		dropped := d.outbox.discard(it.ForHost)
		if !d.outbox.file.savedBy(time.Now().Add(saveReplyWait)) {
			return nil, newVerbError(ErrVerbCommandFailed, "TUIOS removed the messages from memory. They can return after a restart. Check the disk before restarting.")
		}
		return map[string]any{
			"type":      "attention_dismissed",
			"id":        it.ID,
			"kind":      it.Kind,
			"for_host":  it.ForHost,
			"discarded": dropped,
			"dismissed": true,
		}, nil
	}
	if it.Kind == AttentionHeldMail {
		d.attention.noteHeldDismissed(it.ForHost, it.Count)
	}
	if it.Kind == AttentionResume {
		d.dropOfferedProgram(it)
	}
	if sess := d.manager.GetSession(it.Session); sess != nil {
		switch it.Kind {
		case AttentionFinished:
			sess.MarkTurnSeen(it.Window, it.CompletionSeq)
		case AttentionMail:
			d.markHumanThreadRead(sess, it.Thread)
		}
	}
	return map[string]any{
		"type":      "attention_dismissed",
		"id":        it.ID,
		"kind":      it.Kind,
		"session":   it.Session,
		"dismissed": true,
	}, nil
}

func (d *Daemon) checkLinkDismissHeld(cs *connState, id string) *verbError {
	if cs == nil || !cs.viaLink {
		return nil
	}
	it, ok := d.attentionItemAnywhere(id)
	if ok && it.Host == "" && it.Given != nil {
		return givenLineForbidden("dismisses")
	}
	if !ok || it.Host != "" || it.RequestID == "" || d.linkPolicy(cs).Allows(config.LinkAllowRespond) {
		return nil
	}
	return linkForbidden(d, cs, "dismiss-attention", []string{config.LinkAllowRespond},
		"the item holds a question from an agent. A dismiss ends that question for the agent, as an answer does")
}

func (d *Daemon) markHumanThreadRead(sess *Session, thread uint64) {
	if thread == 0 {
		return
	}
	raw, err := jsonx.Marshal(map[string]any{
		"session": sess.Name(),
		"to":      AgentInboxHuman,
		"thread":  thread,
		"limit":   agentMailboxMaxMessages,
	})
	if err != nil {
		return
	}
	_, _ = d.verbReadAgentMessages(nil, raw)
}
