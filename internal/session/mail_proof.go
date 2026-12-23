package session

import (
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

const mailHeldLook = time.Minute

const agentStartSlack = time.Second

const (
	mailHeldPrompt = "the agent waits on a prompt"
	mailHeldScreen = "the screen shows a prompt"
	mailHeldTyping = "the person types in the pane"
	mailHeldKey    = "the person pressed a key, so the text is in the prompt box and is not sent"
	mailHeldDialog = "a prompt opened, so the text is typed and is not sent"
	mailHeldGone   = "the agent is not in front in the pane"
	mailHeldDraft  = "the prompt box holds text"
	mailHeldBox    = "tuios cannot see the prompt box"
	mailHeldSmall  = "the pane is too small to show the prompt box"
	mailHeldCut    = "the pane is too small to show all of the prompt box, and the person typed in the pane, so there can be text that tuios cannot see"
	mailHeldKeys   = "the person typed in the pane, and tuios cannot read the prompt box of this agent"
)

func mailUnproven(why string) bool {
	switch why {
	case mailHeldGone, mailHeldDraft, mailHeldBox, mailHeldSmall, mailHeldCut, mailHeldKeys:
		return true
	}
	return false
}

const mailBoxRows = 8

func mailHeldAdvice(why string) string {
	switch why {
	case mailHeldSmall, mailHeldCut:
		return "Make the pane larger: it needs " + strconv.Itoa(mailBoxRows) + " rows or more inside its border. tuios then sends the mail."
	case mailHeldDraft, mailHeldKey:
		return "Ask the person to send or delete the text in the prompt box. tuios does not send mail over it."
	case mailHeldKeys:
		return "Ask the person to look at the prompt box and to send the text in it, or tell the agent to read its mail."
	case mailHeldBox:
		return "The agent can show a menu or a dialog. Close it, and tuios then sends the mail."
	case mailHeldDialog:
		return "Answer the prompt, then look at the prompt box: the text of the mail can be in it."
	case mailHeldGone:
		return "Start the agent again in the pane, or stop the program that is in front of it."
	}
	return ""
}

type inputUse uint8

const (
	inputMail inputUse = iota
	inputAsk
	inputLaunch
	inputQueued
	inputRaw
	inputKeys
	inputResume
)

type mailProof struct {
	pty     *PTY
	keyAt   int64
	harness string
	front   bool
	rest    bool
	unseen  bool
}

// agentInput checks the destination on its own daemon. A Stop report is
// evidence of rest even if the input row is below the pane. A draft, recent
// key or menu always wins over that report, and so does a key that the person
// did not follow with Enter, also when it came before the report.
func (d *Daemon) agentInput(sess *Session, window string, use inputUse) (string, mailProof) {
	sess.stateMu.RLock()
	target, ok := findWindowState(sess.state, window)
	claim := sess.agentClaims[window]
	sess.stateMu.RUnlock()
	if !ok {
		return "the window is gone", mailProof{}
	}
	pty := sess.GetPTY(target.PTYID)
	if pty == nil || pty.IsExited() {
		return mailHeldGone, mailProof{}
	}
	hid := firstNonEmpty(target.AgentHarness, claim.harness)
	p := mailProof{pty: pty, keyAt: pty.humanKeyAt.Load(), harness: hid}
	if p.keyAt > 0 && time.Since(time.Unix(0, p.keyAt)) < queueTypingQuiet {
		return mailHeldTyping, p
	}
	if use == inputResume {
		if hid == "" && target.AgentLaunch != nil {
			hid = target.AgentLaunch.Harness
		}
		if box := d.readMailBox(sess, window, pty, hid); box.Form {
			return mailHeldScreen, p
		} else if box.Draft {
			return mailHeldDraft, p
		}
		return "", p
	}
	if hid == "" && use != inputMail {
		return "", p
	}
	if use == inputQueued || use == inputLaunch {
		if info, running := d.foregroundResolver(sess)(target.PTYID); running && info.atShell() && plainShell(info) {
			if use == inputLaunch {
				return mailHeldGone, p
			}
			p.harness = ""
			return "", p
		}
	}
	rest := fanReadyStates[target.AgentState.Name()]
	if target.AgentState == AgentStateNeedsInput || use == inputMail && !rest {
		return mailHeldPrompt, p
	}
	p.rest = rest
	p.front = use == inputMail || use == inputAsk || use == inputRaw || use == inputKeys
	pid := 0
	if p.front {
		var front bool
		pid, front = d.agentInFront(sess, target)
		if !front {
			return mailHeldGone, p
		}
	}
	reg := d.agentMatcher.registry
	if _, blocked := screenBlocked(pty, hid, reg); blocked {
		return mailHeldScreen, p
	}
	reported := rest && (claim.source == AgentSourceProgram ||
		claim.source == AgentSourceReport && (target.AgentState == AgentStateDone || target.AgentSessionID != ""))
	typed := p.keyAt > 0 && !(reported && p.keyAt <= target.AgentStateAt && pty.humanDraftAt.Load() < p.keyAt) && !keyBeforeStart(p.keyAt, pid)
	p.unseen = !typed && (reported || use == inputLaunch)
	if d.paneProtocol(window) != "" || !reg.HasBoxRule(hid) {
		if typed {
			return mailHeldKeys, p
		}
		return "", p
	}
	switch box := d.readMailBox(sess, window, pty, hid); {
	case box.Form:
		return mailHeldScreen, p
	case box.Draft && use == inputKeys && pty.ownText.Load() == p.keyAt+1:
		return "", p
	case box.Draft:
		return mailHeldDraft, p
	case !box.Known && !p.unseen:
		if _, rows := pty.Size(); rows < mailBoxRows {
			return mailHeldSmall, p
		}
		return mailHeldBox, p
	case box.Cut && typed:
		return mailHeldCut, p
	}
	return "", p
}

// agentTyping is agentInput for a verb that types into a pane. The person is not
// held. With allowBlocked the caller has read the prompt that waits, so the
// prompt does not hold the text, and the proof has no pane to check again.
func (d *Daemon) agentTyping(cs *connState, sess *Session, window string, use inputUse, allowBlocked bool) (mailProof, *verbError) {
	if use != inputAsk && d.mayActAsHuman(cs) {
		if pty, err := d.resolvePTYForTarget(sess, window); err == nil {
			pty.ownText.Store(0)
		}
		return mailProof{}, nil
	}
	why, proof := d.agentInput(sess, window, use)
	if allowBlocked && (why == mailHeldPrompt || why == mailHeldScreen) {
		return mailProof{}, nil
	}
	if why == "" && use != inputKeys {
		proof.pty.ownText.Store(proof.keyAt + 1)
	}
	return proof, inputHeld(why)
}

func (d *Daemon) typingLost(sess *Session, window string, p mailProof) *verbError {
	if p.pty == nil {
		return nil
	}
	return inputHeld(d.mailProofLost(sess, window, p))
}

func inputHeld(why string) *verbError {
	switch why {
	case "":
		return nil
	case mailHeldDraft:
		why = "the input box contains a draft"
	case mailHeldTyping:
		why = "the person pressed a key in the last three seconds"
	}
	return newVerbError(ErrVerbAgentBlocked, "Input held because "+why+". Check the pane before you try again.")
}

func (d *Daemon) mailProofLost(sess *Session, window string, p mailProof) string {
	sess.stateMu.RLock()
	target, ok := findWindowState(sess.state, window)
	claim := sess.agentClaims[window]
	sess.stateMu.RUnlock()
	if !ok || target.PTYID != p.pty.ID || p.pty.IsExited() {
		return mailHeldGone
	}
	if p.pty.humanKeyAt.Load() != p.keyAt {
		return mailHeldKey
	}
	if p.harness == "" && !p.front {
		return ""
	}
	if p.harness != firstNonEmpty(target.AgentHarness, claim.harness) || target.AgentState == AgentStateNeedsInput {
		return mailHeldDialog
	}
	reg := d.agentMatcher.registry
	if _, blocked := screenBlocked(p.pty, p.harness, reg); blocked {
		return mailHeldDialog
	}
	echo := false
	if d.paneProtocol(window) == "" && reg.HasBoxRule(p.harness) {
		box := d.readMailBox(sess, window, p.pty, p.harness)
		if box.Form || !box.Known && !p.unseen {
			return mailHeldDialog
		}
		echo = box.Draft && claim.source == AgentSourceDetect && target.AgentState == AgentStateWorking
	}
	if p.rest && !echo && !fanReadyStates[target.AgentState.Name()] {
		return mailHeldDialog
	}
	if p.front {
		if _, front := d.agentInFront(sess, target); !front {
			return mailHeldGone
		}
	}
	return ""
}

func (d *Daemon) agentInFront(sess *Session, w WindowState) (pid int, front bool) {
	info, running := d.foregroundResolver(sess)(w.PTYID)
	if !running {
		return 0, false
	}
	if d.paneProtocol(w.ID) != "" {
		return info.pid, true
	}
	det, known := d.agentMatcher.identifyDetail(info)
	if w.AgentHarness != "" {
		return det.proc.pid, known && det.harness == w.AgentHarness
	}
	return info.pid, !info.atShell()
}

func keyBeforeStart(keyAt int64, pid int) bool {
	at, ok := procinfo.StartedAt(pid)
	return ok && time.Unix(0, keyAt).Before(at.Add(agentStartSlack))
}

func (d *Daemon) readMailBox(sess *Session, window string, pty *PTY, hid string) harness.Box {
	_, rows := pty.Size()
	tail, shown, below := pty.tailShownBelow(rows)
	return d.agentMatcher.registry.ReadMailBox(hid, tail, shown, below, d.activity.prompts(sess.ID, window)...)
}

func readBox(pty *PTY, hid string, reg *harness.Registry) harness.Box {
	tail, shown, below := pty.tailShownBelow(reg.ScreenLines(hid))
	return reg.ReadBox(hid, tail, shown, below)
}

func (d *Daemon) mailHeldLocked(e *queueEntry) bool {
	if !e.mailWake || e.told {
		return false
	}
	if e.heldAt.IsZero() {
		e.heldAt = time.Now()
	}
	e.told = time.Since(e.heldAt) >= d.mailWake.gapFor()
	return e.told
}

func (d *Daemon) tellMailHeld(sess *Session, w WindowState, why string) {
	if w.StartedBy == nil || w.AgentLink == nil {
		return
	}
	sum, _ := d.agents.unannounced(sess.Name(), w.ID)
	if sum.unread == 0 {
		return
	}
	name := windowLabelOf(w)
	if name == "" {
		name = shortWindowID(w.ID)
	}
	messages := "1 unread message"
	if sum.unread != 1 {
		messages = strconv.Itoa(sum.unread) + " unread messages"
	}
	if advice := mailHeldAdvice(why); advice != "" {
		why += ". " + advice
	}
	d.mailParent(*w.StartedBy, "", sess, w, "Your agent "+name+" did not get its mail",
		name+" has "+messages+". tuios did not send the mail to the agent: "+strings.TrimSuffix(why, ".")+".\n\n"+
			"Look at the pane with: tuios capture-pane -s "+sess.Name()+" -w "+w.ID, "", "")
}
