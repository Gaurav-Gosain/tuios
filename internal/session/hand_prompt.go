package session

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

const accessOnePrompt = "prompt"

const noLeadProgram = "tuios cannot tell which program runs in the pane of the agent that started this one. Answer the prompt yourself"

func (d *Daemon) promptLeadOf(sess *Session, look promptLook) (WindowState, string) {
	w := look.window
	switch {
	case w.AgentLink == nil || w.StartedBy == nil:
		return WindowState{}, "no agent started this pane"
	case w.Host != "":
		return WindowState{}, "this agent runs on " + w.Host
	case !look.prompt.Whole:
		return WindowState{}, "tuios cannot see all of this prompt"
	case d.hookHolds(sess, w.ID):
		return WindowState{}, "a hook of this agent holds the approval. Answer it in the Inbox"
	case !look.prompt.Answerable() || agentBlockedBy(w) == harness.PromptKindAuth:
		return WindowState{}, "this prompt is answered in the pane"
	}
	leadSess := d.sessionHoldingWindow(w.StartedBy.Window)
	if leadSess == nil {
		return WindowState{}, "the agent that started this pane has ended"
	}
	lead, ok := findWindowState(leadSess.GetState(), w.StartedBy.Window)
	if !ok {
		return WindowState{}, "the agent that started this pane has ended"
	}
	if d.leadMayOnlyDeny(sess, w, look.prompt) {
		return WindowState{}, "a risk rule matched this call, so only you can allow it"
	}
	mark := accessRecord{}
	if d.markAccess(nil, leadSess, lead, &mark); mark.PID == 0 {
		return WindowState{}, noLeadProgram
	}
	return lead, ""
}

func (d *Daemon) hookHolds(sess *Session, window string) bool {
	if d.attention == nil {
		return false
	}
	_, held := d.attention.holdOn(sess.Name(), window)
	return held
}

func (d *Daemon) verbLetLeadAnswer(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string `json:"session"`
		Window     string `json:"window"`
		PromptID   string `json:"prompt_id"`
		HumanNonce string `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, w, verr := d.resolvePromptWindow(cs, p.Session, p.Window)
	if verr != nil {
		return nil, verr
	}
	if !d.callerIsPerson(cs, p.HumanNonce, sess.ID) {
		return nil, hintedVerbError(ErrVerbForbidden, "let-lead-answer is for the person: the caller runs inside a pane of this daemon or over a link", &VerbHint{
			Detail: "Nothing was changed, and no grant allows it. The person presses the key on the item in the Inbox. Ask them with tuios ask-human.",
		})
	}
	if p.PromptID == "" {
		return nil, invalidParam("prompt_id", "prompt_id is required: it names the prompt that the person saw. peek-prompt gives it")
	}

	slot := d.responds.slot(sess.ID + "\x00" + w.ID)
	defer d.responds.release(slot)
	slot.mu.Lock()
	defer slot.mu.Unlock()

	look, verr := d.lookAtPrompt(sess, w.ID)
	switch {
	case verr != nil:
		return nil, verr
	case !look.found:
		return nil, promptChangedError(look.window, look.reason)
	case look.id != p.PromptID:
		return nil, promptChangedError(look.window, "the prompt on the pane is not the one prompt_id names")
	case slot.answered == look.id:
		return nil, promptChangedError(look.window, "this prompt was already answered, by this client or another")
	}
	lead, why := d.promptLeadOf(sess, look)
	if why != "" {
		return nil, invalidParam("window", "no lead can answer this prompt: "+why)
	}
	let := map[string]any{
		"type": "lead_answer_let", "session": sess.Name(), "window": w.ID,
		"lead": lead.ID, "lead_name": windowNameOrID(lead), "prompt_id": look.id,
	}
	if d.access.mayAnswerOnce(lead.ID, w.ID, look.id) {
		return let, nil
	}
	if !d.handOver(lead, w.ID, look.id) {
		return nil, invalidParam("window", "no lead can answer this prompt: "+noLeadProgram)
	}
	LogBasic("Lead pane %s may answer one prompt of %s (prompt %s), set by the person", shortWindowID(lead.ID), shortWindowID(w.ID), look.id)
	d.childWaits.again(w.ID)
	d.childWaitRouted(w.ID, true)
	return let, nil
}

func (d *Daemon) handOver(lead WindowState, child, promptID string) bool {
	r := &accessRecord{
		ID: newApprovalID(), State: AccessAllowed, Kind: AccessLead, Access: accessOnePrompt, Scope: AccessOnce,
		Window: lead.ID, Hand: true, Prompts: map[string]string{child: promptID}, At: time.Now().UnixNano(),
	}
	if sess := d.sessionHoldingWindow(lead.ID); sess != nil {
		d.markAccess(nil, sess, lead, r)
		r.Tasks = nil
	}
	if r.PID == 0 {
		return false
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked(func(r *accessRecord) bool { return r.Hand && r.Prompts[child] != "" })
	s.records = append(s.records, r)
	s.saveLocked()
	return true
}

func (d *Daemon) personAnswers(child string) bool {
	s := &d.access
	if s.held.Load() == 0 || child == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	hit := false
	for _, r := range s.records {
		if _, ok := r.Prompts[child]; ok && r.State == AccessAllowed && r.Scope == AccessOnce {
			delete(r.Prompts, child)
			hit = true
		}
	}
	if hit {
		s.dropLocked(func(r *accessRecord) bool {
			return r.State == AccessAllowed && r.Scope == AccessOnce && len(r.Prompts) == 0
		})
		s.saveLocked()
		LogBasic("The person answers the prompt of %s, so no lead may answer it now", shortWindowID(child))
	}
	return hit
}

func (d *Daemon) noteTyped(pty *PTY, data []byte) {
	if len(data) == 0 || isFocusReport(data) || isMouseReport(data) {
		return
	}
	pty.typedAt.Store(time.Now().UnixNano())
	if d.access.held.Load() != 0 && d.personAnswers(pty.windowID) {
		go d.childWaitAgain(pty.windowID)
	}
}

func (d *Daemon) childWaitAgain(window string) {
	d.childWaits.again(window)
	d.childWaitLook(window)
}

func (s *accessStore) onlyPrompt(child, promptID string) {
	if s.held.Load() == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dropLocked(func(r *accessRecord) bool { return r.Hand && r.Prompts[child] != "" && r.Prompts[child] != promptID }) {
		s.saveLocked()
	}
}

func (s *accessStore) useOnce(lead, child, promptID string) (handed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	used := false
	for _, r := range s.records {
		if r.State == AccessAllowed && r.Scope == AccessOnce && r.Window == lead && r.Prompts[child] == promptID {
			used, handed = true, handed || r.Hand
			delete(r.Prompts, child)
		}
	}
	if used {
		s.dropLocked(func(r *accessRecord) bool {
			return r.State == AccessAllowed && r.Scope == AccessOnce && r.Window == lead && len(r.Prompts) == 0
		})
		s.saveLocked()
	}
	return handed
}

func (d *Daemon) countHanded(leadID string, kind leadKinds) {
	if kind != leadTools {
		return
	}
	sess := d.sessionHoldingWindow(leadID)
	if sess == nil {
		return
	}
	lead, ok := findWindowState(sess.GetState(), leadID)
	if !ok {
		return
	}
	mark := accessRecord{Kind: AccessLead, Access: LeadAnswerTools, Window: leadID}
	d.markAccess(nil, sess, lead, &mark)
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	d.endAccessLocked(func(r *accessRecord) bool {
		return r.State == accessCounted && r.Window == leadID && !d.accessStands(r)
	})
	i := slices.IndexFunc(s.records, func(r *accessRecord) bool {
		return r.State == accessCounted && r.Window == leadID && r.Access == LeadAnswerTools
	})
	if i < 0 {
		i = len(s.records)
		tally := mark
		tally.ID, tally.State, tally.Tasks = newApprovalID(), accessCounted, nil
		s.records = append(s.records, &tally)
	}
	tally := s.records[i]
	tally.Count, tally.At = tally.Count+1, time.Now().UnixNano()
	if tally.Count >= leadHandedToAsk && !tally.Asked && d.manager.grants.leadOf(leadID)&kind == 0 &&
		s.findLocked(AccessLead, LeadAnswerTools, leadID, "") == nil && d.leadMayHold(lead, kind, 0) == "" {
		ask := mark
		ask.ID, ask.Count, ask.At = newApprovalID(), tally.Count, tally.At
		tally.Asked = d.openAccessLocked(&ask) == nil
	}
	s.saveLocked()
}
