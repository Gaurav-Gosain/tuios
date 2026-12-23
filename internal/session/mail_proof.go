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

type mailProof struct {
	pty   *PTY
	keyAt int64
}

func (d *Daemon) mailProof(sess *Session, window string) (string, mailProof) {
	target, ok := findWindowState(sess.GetState(), window)
	if !ok {
		return "the window is gone", mailProof{}
	}
	if !fanReadyStates[target.AgentState.Name()] {
		return mailHeldPrompt, mailProof{}
	}
	pty, err := d.resolvePTYForTarget(sess, window)
	if err != nil {
		return "the window is gone", mailProof{}
	}
	p := mailProof{pty: pty, keyAt: pty.humanKeyAt.Load()}
	if p.keyAt > 0 && time.Since(time.Unix(0, p.keyAt)) < queueTypingQuiet {
		return mailHeldTyping, p
	}
	pid, front := d.agentInFront(sess, target)
	if !front {
		return mailHeldGone, p
	}
	reg := d.agentMatcher.registry
	if _, blocked := screenBlocked(pty, target.AgentHarness, reg); blocked {
		return mailHeldScreen, p
	}
	if d.paneProtocol(window) != "" || !reg.HasBoxRule(target.AgentHarness) {
		if p.keyAt > 0 && !keyBeforeStart(p.keyAt, pid) {
			return mailHeldKeys, p
		}
		return "", p
	}
	switch box := readMailBox(pty, target.AgentHarness, reg); {
	case box.Draft:
		return mailHeldDraft, p
	case !box.Known:
		if _, rows := pty.Size(); rows < mailBoxRows {
			return mailHeldSmall, p
		}
		return mailHeldBox, p
	case box.Cut && p.keyAt > 0 && !keyBeforeStart(p.keyAt, pid):
		return mailHeldCut, p
	}
	return "", p
}

func (d *Daemon) mailProofLost(sess *Session, window string, p mailProof) string {
	sess.stateMu.RLock()
	target, ok := findWindowState(sess.state, window)
	source := sess.agentClaims[window].source
	sess.stateMu.RUnlock()
	if !ok {
		return "the window is gone"
	}
	if p.pty.humanKeyAt.Load() != p.keyAt {
		return mailHeldKey
	}
	reg := d.agentMatcher.registry
	echo := false
	if d.paneProtocol(window) == "" && reg.HasBoxRule(target.AgentHarness) {
		box := readMailBox(p.pty, target.AgentHarness, reg)
		if !box.Known {
			return mailHeldDialog
		}
		echo = box.Draft && source == AgentSourceDetect && target.AgentState == AgentStateWorking
	}
	if !echo && !fanReadyStates[target.AgentState.Name()] {
		return mailHeldDialog
	}
	if _, front := d.agentInFront(sess, target); !front {
		return mailHeldGone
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

func readMailBox(pty *PTY, hid string, reg *harness.Registry) harness.Box {
	_, rows := pty.Size()
	tail, shown, below := pty.tailShownBelow(rows)
	return reg.ReadMailBox(hid, tail, shown, below)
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
