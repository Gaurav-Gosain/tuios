package session

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// What became of a prompt that read-agent is asked about.
const (
	PromptAnswerQueued   = "queued"
	PromptAnswerNotTaken = "not-taken"
	PromptAnswerWorking  = "working"
	PromptAnswerAsks     = "asks"
	PromptAnswerAnswered = "answered"
	PromptAnswerStopped  = "stopped"
	PromptAnswerGone     = "gone"
	PromptAnswerUnclear  = "unclear"
	PromptAnswerUnknown  = "unknown"
)

// What shows that the agent took a prompt.
const (
	PromptProofRecord = "conversation"
	PromptProofState  = "state"
)

const (
	waitForAnswer = "answer"
	waitForTaken  = "taken"
)

const (
	answerWaitDefault = 5 * time.Minute
	answerWaitMax     = 24 * time.Hour
	answerPoll        = 250 * time.Millisecond
	answerPollMax     = 5 * time.Second
	answerRecordLag   = 10 * time.Second
	answerNoRecordLag = time.Second
	answerSettle      = 10 * time.Second
)

// ReadAgentPrompt says what became of one prompt. Taken is true when the agent
// took it. Proof is conversation when its record holds the prompt, and state
// when only the state of the pane says so. SentAt is when it was typed, in
// unix milliseconds, 0 while it waits. Final is a status that does not change
// without someone doing something. asks is not final for 10 seconds after someone
// typed into the pane, while the pane shows the same prompt: the agent has not
// said yet if it took that answer.
type ReadAgentPrompt struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Taken     bool   `json:"taken"`
	Proof     string `json:"proof,omitempty"`
	SentAt    int64  `json:"sent_at,omitempty"`
	Final     bool   `json:"final"`
	Position  int    `json:"position,omitempty"`
	BlockedBy string `json:"blocked_by,omitempty"`
}

func noPromptError(id, session string) *verbError {
	return verbErrParam(ErrVerbInvalidParams, "tuios knows no prompt "+echoName(id)+" in session "+echoName(session), "answer_to", "Nothing was read. The daemon keeps the last 256 prompts and forgets them when it restarts. Name the session of the pane with -s. To see the turns of the agent, run tuios read-agent with --list.")
}

func (d *Daemon) readAnswer(cs *connState, session, window, id, wait string, timeout int, earlier bool) (any, *verbError) {
	p, known := d.queue.sent.get(id)
	home := d.sessionHoldingWindow(p.Window)
	if home == nil && known {
		home = d.manager.GetSessionByID(p.Session)
	}
	sess := home
	if session != "" || home == nil {
		var verr *verbError
		if sess, verr = d.resolveVerbSession(cs, session); verr != nil {
			return nil, verr
		}
	}
	if !known || p.Expired || home == nil || home.ID != sess.ID {
		return nil, noPromptError(id, sess.Name())
	}
	if window != "" && window != p.Window {
		windows := sess.GetState().Windows
		i, err := findWindowStateIndex(windows, window)
		switch {
		case err == nil && windows[i].ID != p.Window:
			return nil, invalidParam("window", "prompt "+echoName(id)+" went to window "+shortWindowID(p.Window)+", not to "+shortWindowID(windows[i].ID))
		case err != nil && sess.holdsWindowID(p.Window):
			return nil, mapResolveErr(err, sess)
		}
	}
	read := d.readsNews(cs, func(w string, state AgentState) bool { return wait == waitForAnswer && coversRest(p.Window)(w, state) })
	told := func(out *ReadAgentResult) (any, *verbError) {
		if current, ok := d.queue.sent.get(id); !ok || current.Expired {
			return nil, noPromptError(id, sess.Name())
		}
		d.crewInteraction(cs, sess, "read", p.Window, "")
		d.noteReadFinish(cs, p.Window, out.finishedAt)
		return out.showEarlier(earlier), nil
	}
	defer read()
	if wait == "" {
		return told(d.promptAnswer(sess, id, waitForAnswer))
	}
	gone, stop := askCancel(cs)
	defer stop()
	end := time.Now().Add(min(durationOr(timeout, answerWaitDefault), answerWaitMax))
	for {
		start := time.Now()
		out := d.promptAnswer(sess, id, wait)
		left := time.Until(end)
		if out.Prompt.Final || wait == waitForTaken && out.Prompt.Proof == PromptProofRecord || left <= 0 {
			return told(out)
		}
		pause := time.NewTimer(min(max(answerPoll, 10*time.Since(start)), answerPollMax, left))
		select {
		case <-pause.C:
		case <-gone:
			pause.Stop()
			return nil, newVerbError(ErrVerbInternal, "the caller went away")
		case <-d.ctx.Done():
			pause.Stop()
			return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
		}
		if now := d.sessionHoldingWindow(p.Window); now != nil && now.ID != sess.ID {
			return nil, noPromptError(id, sess.Name())
		}
	}
}

func (q *agentQueues) entryOf(window, id string) (state, waits string) {
	state, waits, _, _ = q.entryStatus(window, id)
	return
}

func (q *agentQueues) entryStatus(window, id string) (state, waits, blocker string, position int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if pq := q.panes[window]; pq != nil {
		for i, e := range pq.entries {
			if e.id == id {
				if head := pq.entries[0]; head != e && head.state == queueStalled {
					blocker = head.id
				}
				return e.state, e.waits, blocker, i + 1
			}
		}
	}
	return "", "", "", 0
}

func (d *Daemon) promptAnswer(sess *Session, id, wait string) *ReadAgentResult {
	first, _ := d.queue.sent.get(id)
	entry, waits, blocker, position := d.queue.entryStatus(first.Window, id)
	p, ok := d.queue.sent.get(id)
	if !ok {
		p = first
	}
	said := &ReadAgentPrompt{ID: id, Taken: p.Took}
	out := &ReadAgentResult{Type: "agent_read", Session: sess.Name(), Window: p.Window, Name: shortWindowID(p.Window), Prompt: said, Turns: []ReadAgentTurn{}, Untrusted: true}
	if p.At > 0 {
		said.SentAt = p.At / int64(time.Millisecond)
	}
	if p.Took {
		said.Proof = PromptProofState
	}
	is := func(status string, final bool, note string) *ReadAgentResult {
		said.Status, said.Final, out.Note = status, final, note
		return out
	}
	w, open := findWindowStatePtr(sess.GetState(), p.Window)
	if !open {
		return is(PromptAnswerGone, true, "The pane closed.")
	}
	out.Wait = d.queue.deliveryWait(w.ID)
	out.Name, out.State = firstNonEmpty(windowLabelOf(w), out.Name), w.ShownAgentState().Name()
	here, asks := isAgentWindow(*w), w.AgentState == AgentStateNeedsInput
	stillAsks := asks && !d.answeredJustNow(sess, w)
	peek := "The agent waits on a prompt. To see it, run tuios peek-prompt " + paneArgs(sess, w.ID)
	if p.At == 0 {
		said.Position, said.BlockedBy = position, blocker
		switch {
		case p.Dropped != "":
			return is(PromptAnswerGone, true, "The text was not typed, and it left the queue: "+p.Dropped+".")
		case entry == "":
			return is(PromptAnswerGone, true, "The text was not typed, and it left the queue. Someone dropped it, or the agent left the pane.")
		case blocker != "":
			args := paneArgs(sess, w.ID)
			note := "Message " + blocker + " stalled. Your text stays queued. Check the pane with tuios capture-pane " + args + "."
			if head, ok := d.queue.sent.get(blocker); ok && head.Position.Protocol && !head.Position.Staged {
				return is(PromptAnswerQueued, true, note+" The agent can still take that message. Check it with tuios read-agent "+args+" --answer-to "+blocker)
			}
			return is(PromptAnswerQueued, true, note+" To discard the stalled message, run tuios queue rm "+args+" "+blocker)
		case asks:
			return is(PromptAnswerAsks, stillAsks, peek+". Your text stays in the queue until someone answers the prompt.")
		case waits != "":
			return is(PromptAnswerQueued, false, "The text waits in the queue: "+waits)
		}
		return is(PromptAnswerQueued, false, "The text waits in the queue. tuios types it when the agent comes to rest.")
	}

	if p.Dropped != "" {
		return is(PromptAnswerGone, true, "The prompt left the queue. Check the pane before you send it again.")
	}
	turns, i, verr := d.turnsSince(sess, w, p)
	if p.Position.legacy() && i >= 0 && !p.Position.legacySource(turns[i]) {
		i = -1
	}
	if i == ambiguousTurn {
		return is(PromptAnswerUnknown, true, "The conversation does not identify this prompt. To check the turns, run tuios read-agent "+paneArgs(sess, w.ID)+" --list 10")
	}
	age, lag := time.Since(time.Unix(0, p.At)), answerRecordLag
	if wait == waitForTaken {
		lag = recordLag(verr)
	}
	if i < 0 {
		look := " To see the pane, run tuios capture-pane " + paneArgs(sess, w.ID)
		switch {
		case !here:
			return is(PromptAnswerGone, true, "The agent left the pane, and its conversation does not have the text.")
		case asks:
			return is(PromptAnswerAsks, stillAsks, peek)
		case p.Position.legacy() && d.readDraftGate(sess, w).draft:
			said.Taken, said.Proof = false, ""
			return is(PromptAnswerNotTaken, p.Stalled, legacyDraft+look)
		case p.Stalled && p.Position.Ticket != "":
			return is(PromptAnswerUnknown, true, "The queued prompt stalled. The pane did not confirm a turn for this prompt."+look)
		case p.Stalled:
			return is(PromptAnswerNotTaken, true, "tuios typed the text, but the agent shows no sign that it took it. The text can still be in the input box."+look)
		case p.Position.Ticket != "" && !p.Took:
			return is(PromptAnswerUnknown, false, "The pane has not confirmed a turn for this prompt.")
		case p.Position.Ticket == "" && p.Took && verr == nil && d.readDraftGate(sess, w).draft:
			said.Taken, said.Proof = false, ""
			return is(PromptAnswerNotTaken, age >= answerRecordLag, "The input box holds text, and the conversation of the agent does not have yours. It can still be in the box."+look)
		case !p.Took:
			return is(PromptAnswerNotTaken, false, "tuios typed the text. The agent has not taken it yet.")
		case age < lag || agentStateBusy(w.AgentState) && wait != waitForTaken:
			return is(PromptAnswerWorking, false, "")
		}
		note := "The agent took a text at that time, but tuios does not find this text in its conversation."
		if verr != nil {
			note = "The agent took a text at that time, but tuios cannot read its conversation: " + verr.Message + "."
		}
		return is(PromptAnswerUnclear, true, note+look)
	}

	turn := turns[i]
	said.Taken, said.Proof = true, PromptProofRecord
	d.queue.sent.took(id)
	switch turn.End {
	case "":
	case transcriptview.EndAnswered:
		if i == len(turns)-1 && finishState(w.ShownAgentState()) {
			out.finishedAt = w.AgentStateAt
		}
		out.Turns = []ReadAgentTurn{turn}
		note := ""
		if len(turn.asks) > 1 {
			note = "The agent took more than one text in this turn. The answer is to all of them."
		}
		found := false
		for _, t := range turns[i+1:] {
			if t.Started != "" {
				found = true
				break
			}
		}
		if found {
			note = "The agent worked again after this answer, and no prompt started that turn. To read it, run tuios read-agent " + paneArgs(sess, w.ID)
		}
		return is(PromptAnswerAnswered, true, note)
	default:
		out.Turns = []ReadAgentTurn{turn}
		return is(PromptAnswerStopped, true, "")
	}
	out.Open = &turn
	rested := agentRestStates[w.AgentState.Name()] && w.AgentStateAt > p.At && time.Since(time.Unix(0, w.AgentStateAt)) > answerRecordLag
	switch {
	case !here:
		return is(PromptAnswerGone, true, "The agent left the pane before it answered.")
	case !d.inConversation(sess, w.ID, turn):
		return is(PromptAnswerGone, true, "The agent went to another conversation before it answered.")
	case asks:
		return is(PromptAnswerAsks, stillAsks, peek)
	case rested:
		return is(PromptAnswerStopped, true, "The agent came to rest, and its conversation has no final message for this text.")
	}
	return is(PromptAnswerWorking, false, "")
}

func recordLag(verr *verbError) time.Duration {
	switch {
	case verr != nil && verr.Code == ErrVerbUnsupportedHarness:
		return 0
	case verr != nil && verr.Code == ErrVerbNoTranscript:
		return answerNoRecordLag
	}
	return answerRecordLag
}

type typedAnswer struct {
	prompt string
	at     int64
}

func (d *Daemon) noteAnswer(pty *PTY) {
	sess := pty.home.Load()
	if sess == nil || !sess.paneAsks(pty.windowID) {
		return
	}
	look, _ := d.lookAtPrompt(sess, pty.windowID)
	pty.answered.Store(&typedAnswer{prompt: look.id, at: time.Now().UnixNano()})
}

func (d *Daemon) answeredJustNow(sess *Session, w *WindowState) bool {
	pty := sess.GetPTY(w.PTYID)
	if pty == nil {
		return false
	}
	last := pty.answered.Load()
	if last == nil || last.at <= w.AgentStateAt || time.Since(time.Unix(0, last.at)) >= answerSettle {
		return false
	}
	look, _ := d.lookAtPrompt(sess, w.ID)
	return look.id == "" || last.prompt == "" || look.id == last.prompt
}

func (d *Daemon) inConversation(sess *Session, window string, t ReadAgentTurn) bool {
	if d.paneProtocol(window) != "" {
		_, now := d.protoTurns.read(window)
		return t.Conversation == now
	}
	now, ok := sess.joinedConversation(window)
	return !ok || now.path == t.path
}

func (d *Daemon) turnsSince(sess *Session, w *WindowState, p sentPrompt) ([]ReadAgentTurn, int, *verbError) {
	floor := p.floor()
	turns, _, verr := d.conversationTurns(sess, w, "", true, func(turns []ReadAgentTurn) bool {
		if p.Position.Path != "" {
			for _, turn := range turns {
				if turn.path == p.Position.Path && len(turn.asks) > 0 {
					return turn.asks[0].Offset <= p.Position.Offset
				}
			}
			return false
		}
		return len(turns) > 0 && turns[0].AskedAt > 0 && turns[0].AskedAt < floor
	})
	if verr != nil {
		return nil, -1, verr
	}
	return turns, answeringTurn(d.queue.sent.typedInto(w.ID), p.ID, turns, d.paneProtocol(w.ID) != ""), nil
}
