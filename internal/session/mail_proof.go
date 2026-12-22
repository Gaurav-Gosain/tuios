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
	mailHeldKeys   = "the person typed in the pane, and tuios cannot read the prompt box of this agent"
)

func mailUnproven(why string) bool {
	switch why {
	case mailHeldGone, mailHeldDraft, mailHeldBox, mailHeldKeys:
		return true
	}
	return false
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
	if target.AgentState == AgentStateNeedsInput {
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
	switch draft, known := boxDraft(pty, target.AgentHarness, reg); {
	case !known:
		return mailHeldBox, p
	case draft:
		return mailHeldDraft, p
	}
	return "", p
}

func (d *Daemon) mailProofLost(sess *Session, window string, p mailProof) string {
	target, ok := findWindowState(sess.GetState(), window)
	switch {
	case !ok:
		return "the window is gone"
	case target.AgentState == AgentStateNeedsInput:
		return mailHeldDialog
	case p.pty.humanKeyAt.Load() != p.keyAt:
		return mailHeldKey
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

func boxDraft(pty *PTY, hid string, reg *harness.Registry) (draft, known bool) {
	tail, shown := pty.tailShown(reg.ScreenLines(hid))
	return reg.BoxDraft(hid, tail, shown)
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
	d.mailParent(*w.StartedBy, "", sess, w, "Your agent "+name+" did not get its mail",
		name+" has "+messages+". tuios did not send the mail to the agent: "+strings.TrimSuffix(why, ".")+".\n\n"+
			"Look at the pane with: tuios capture-pane -s "+sess.Name()+" -w "+w.ID, "", "")
}
