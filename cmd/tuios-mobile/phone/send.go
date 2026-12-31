package phone

import (
	"cmp"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	sendAgain   = 5 * time.Second
	sureFor     = 10 * time.Minute
	maxPictures = 8
	maxMessage  = 16 << 10
	pictureRoom = 280
)

type sends struct {
	after map[string]time.Time
	wake  func()
	texts map[queuedKey]queuedText
	kept  int
	carry map[string]carryStep
	gen   int
}

var (
	errRetryExpired = errors.New("The time to retry has passed. Check the conversation before you send again.")
	errNoText       = errors.New("Type a message first.")
	errTooLong      = errors.New("The message is too long. Shorten it and try again.")
	errNotSaved     = errors.New("Not sent: the device cannot save the message. Free some space and try again.")
)

type message struct {
	Text     string
	Images   [][]byte
	Files    []sentFile
	Comments []replyComment
	Starts   bool
	Saved    bool
	reply    *recipient
	Draft    string
	ID       string
}

func (a *App) send(r Route, m message) (id string, err error) {
	m.Text = strings.TrimSpace(m.Text)
	words := commentMessage(m.Comments, m.Text)
	size := len(words) + len(m.Images)*pictureRoom
	for _, f := range m.Files {
		size += pictureRoom + len(f.Name)
		if !f.here() {
			size += len(f.Path)
		}
	}
	switch {
	case words == "" && len(m.Images) == 0 && len(m.Files) == 0:
		return "", errNoText
	case size > maxMessage:
		return "", errTooLong
	}
	var to dc.Expect
	if m.reply != nil {
		to = m.reply.agent
	} else {
		to = a.sawAgent(r)
		to.Harness = cmp.Or(to.Harness, r.Harness)
	}
	if m.Saved && (to.AgentSessionID == "" || to.Harness == "") {
		return "", errors.New("The app cannot identify this saved conversation. Check the conversation in the terminal before you reply.")
	}
	u := Unsent{ID: cmp.Or(m.ID, "phone-"+rand.Text()), Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: to.Harness, Talk: to.AgentSessionID,
		Text: m.Text, Images: m.Images, Files: m.Files, Comments: m.Comments, Starts: m.Starts, At: a.now().UnixNano(), State: sendWaits, Mail: to.Harness == ""}
	if m.Draft != "" {
		err = a.out.change(m.Draft, func(old *Unsent) { *old = u })
	} else {
		err = a.out.add(u)
	}
	if err != nil {
		return "", errNotSaved
	}
	a.redraw()
	return u.ID, nil
}

func (a *App) sendOnce(id string) {
	_ = a.out.change(id, func(u *Unsent) {
		if u.State == sendAsks || u.State == sendRefused {
			u.State, u.Why, u.Daemon = sendWaits, "", ""
		}
	})
	a.redraw()
}

func (a *App) sendAnyway(id string) {
	_ = a.out.change(id, func(u *Unsent) {
		if u.State != sendOther {
			return
		}
		if now := a.sawAgent(u.route()); now.Harness != "" {
			u.Title, u.Harness, u.Talk, u.Mail = a.nameAt(u.route()), now.Harness, now.AgentSessionID, false
			u.State, u.Why, u.Daemon = sendWaits, "", ""
		}
	})
	a.redraw()
}

func (u Unsent) to() dc.Expect { return dc.Expect{Harness: u.Harness, AgentSessionID: u.Talk} }

func (u Unsent) forOther(m *Machine) bool {
	now := agentAt(m, u.route())
	if !u.Starts && !u.Mail && u.Harness != "" && (now.Harness != "" || u.Talk != "") {
		to := recipient{u.Window, u.to()}
		return !to.matches(u.Window, now)
	}
	return u.to().Other(now) || u.Harness == "" && now.Harness != ""
}

func (a *App) unsentFor(r Route) []Unsent {
	k := r.key()
	return slices.DeleteFunc(a.out.all(), func(u Unsent) bool { return u.key() != k })
}

func (a *App) pump() {
	if a.sends.wake != nil {
		a.sends.wake()
		a.sends.wake = nil
	}
	held := map[string]bool{}
	var next time.Duration
	for _, u := range a.out.all() {
		k := u.key()
		if held[k] || u.stays() {
			continue
		}
		held[k] = true
		m := a.machineOf(u.Machine)
		if m == nil || m.State.AgentsDisabled || !m.Up() || a.out.held(u.ID) || u.State != sendWaits && u.State != sendUnsure {
			continue
		}
		if u.Starts && !u.listed(m.State) || !m.State.Fresh() {
			continue
		}
		if u.forOther(m) {
			a.out.settle(u.ID, func(v *Unsent) { v.State = u.whenOther() })
			held[k] = u.whenOther() == sendAsks
			a.redraw()
			continue
		}
		if u.State == sendUnsure && (u.Mail || u.Daemon == "" || a.now().Sub(time.Unix(0, u.SentAt)) > sureFor) {
			a.out.settle(u.ID, func(u *Unsent) { u.State = sendAsks })
			a.redraw()
			continue
		}
		if left := a.sends.after[u.ID].Sub(a.now()); left > 0 {
			if next == 0 || left < next {
				next = left
			}
			continue
		}
		if u, ok := a.carry(u); ok {
			a.sendNow(u)
		}
	}
	if next > 0 && a.after != nil {
		a.sends.wake = a.after(next, a.redraw)
	}
}

func (u Unsent) stays() bool { return u.State == sendRefused || u.State == sendOther }

func (u Unsent) whenOther() sendState {
	if u.State == sendUnsure {
		return sendAsks
	}
	return sendOther
}

func (u Unsent) listed(st appui.State) bool {
	return appui.StartedAgent{Session: u.Session, Window: u.Window}.Listed(st)
}

const noRoom = "The device cannot save this message. Free some space. The app tries again."

func (a *App) sendNow(u Unsent) {
	unsure := u.State == sendUnsure
	if a.out.change(u.ID, func(u *Unsent) { u.State, u.Why = sendGoing, "" }) != nil {
		a.out.settle(u.ID, func(u *Unsent) { u.Why = noRoom })
		a.sends.after[u.ID] = a.now().Add(sendAgain)
		a.redraw()
		return
	}
	a.redraw()
	tried := false
	going := func(daemon string) error {
		now := a.workerNow()
		sentAt := now.UnixNano()
		if unsure {
			if now.Sub(time.Unix(0, u.SentAt)) > sureFor {
				return errRetryExpired
			}
			sentAt = u.SentAt
		}
		tried, u.Daemon = true, daemon
		return a.out.change(u.ID, func(u *Unsent) { u.Daemon, u.SentAt = daemon, sentAt })
	}
	release := func() {}
	if a.Hooks.KeepRunning != nil {
		release = a.Hooks.KeepRunning("Sending a message")
	}
	go func() {
		defer release()
		var id string
		var err error
		if len(u.Images) > 0 {
			why, interrupted := a.checkPictures(u.route())
			if interrupted != nil {
				a.later(func() { a.sendDone(u, unsure, false, "", dc.BeforeRequest(interrupted)) })
				return
			}
			if why != "" {
				a.later(func() { a.pictureRefused(u, why) })
				return
			}
		}
		if u.forOther(a.B.Snapshot().machine(u.Machine)) {
			a.later(func() {
				a.out.settle(u.ID, func(v *Unsent) { v.State = u.whenOther() })
				a.redraw()
			})
			return
		}
		if u.Mail {
			if err = going(""); err == nil {
				err = a.B.Mail(u.Machine, u.Session, u.Window, u.whole())
			}
		} else {
			was := u.Daemon
			q := dc.QueuedPrompt{Session: u.Session, Window: u.Window, Text: u.whole(), Images: u.Images, ID: u.ID, Sending: going, Expect: u.to()}
			if unsure {
				q.Instance = was
			}
			id, err = a.B.Queue(u.Machine, q)
		}
		if err == nil {
			a.out.sent(u.ID)
		}
		a.later(func() { a.sendDone(u, unsure, tried, id, err) })
	}()
}

func (a *App) sendDone(u Unsent, unsure, tried bool, id string, err error) {
	set := func(st sendState, why string) {
		a.out.settle(u.ID, func(u *Unsent) { u.State, u.Why = st, why })
	}
	code := dc.VerbErrCode(err)
	switch {
	case err == nil:
		u.Session = a.routeNow(u.route()).Session
		delete(a.sends.after, u.ID)
		a.sends.gen++
		if log := a.form.logs[u.key()]; log != nil && u.Starts {
			log.given = a.now()
		}
		if id != "" && len(u.Images) == 0 {
			a.keepQueuedText(u.route(), u.Daemon, id, u.whole(), recipient{u.Window, u.to()})
		}
		a.endFiles(u)
		if r, over := a.peekTop(); !u.Starts && (!over || r.key() != u.key()) && a.note.Peek().act == "" {
			words := "Queued for " + u.Title
			if u.Mail {
				words = "Sent to " + u.Title
			}
			a.say(words, nil)
		}
	case errors.Is(err, dc.ErrOtherDaemon), errors.Is(err, errRetryExpired):
		set(sendAsks, "")
	case dc.VerbReplyLost(err), tried && code == "" && !dc.VerbNotSent(err):
		set(sendUnsure, "")
		a.sends.after[u.ID] = a.now().Add(sendAgain)
	case dc.VerbNotSent(err), code == dc.ErrVerbTooManyConnections, code == "" && !errors.Is(err, dc.ErrNotPerson):
		back := sendWaits
		if unsure {
			back = sendUnsure
		}
		set(back, "")
		a.sends.after[u.ID] = a.now().Add(sendAgain)
	case unsure:
		set(sendAsks, "")
	case isOther(err):
		set(sendOther, "")
	default:
		set(sendRefused, refusedWords(u.Machine, "write", err))
	}
}

func (a *App) pictureRefused(u Unsent, why string) {
	a.out.settle(u.ID, func(v *Unsent) {
		if u.State == sendUnsure {
			v.State = sendAsks
			return
		}
		v.State, v.Why = sendRefused, why
	})
}

func (a *App) checkPictures(r Route) (string, error) {
	var out struct{ Images bool }
	err := a.B.Call(r.Machine, "queue-prompt", map[string]any{"session": r.Session, "window": r.Window, "check_images": true}, &out)
	if err == nil && out.Images {
		return "", nil
	}
	if dc.VerbErrCode(err) == "forbidden" {
		return r.Machine + " blocks pictures. Allow files and write access for this device.", nil
	}
	if ve, ok := errors.AsType[*dc.VerbCallError](err); ok && ve.Hint != nil && ve.Hint.Param == "parts" {
		return "This agent cannot take pictures. Remove them to send text.", nil
	}
	if CanRetry(err) || dc.VerbReplyLost(err) || dc.VerbErrCode(err) == dc.ErrVerbTooManyConnections {
		return "The connection failed. Connect again to check the picture.", err
	}
	return "This machine cannot confirm picture support. Check the connection and the tuios version.", nil
}

func (a *App) unsentWhy(u Unsent, first bool) string {
	m := a.machineOf(u.Machine)
	switch {
	case u.State == sendGoing:
		return "Sending"
	case u.State == sendRefused:
		return "Not sent. " + u.Why
	case u.State == sendOther:
		if !u.to().Other(agentAt(m, u.route())) {
			return "The app cannot confirm the recipient. Check the conversation before you send this message."
		}
		return agentGone(u.Title)
	case u.State == sendAsks:
		return u.Machine + " did not confirm this message. " + u.Title + " can have it already. Check before you send it again."
	case m == nil:
		return u.Machine + " is not paired with this device."
	case u.State == sendUnsure && !m.Up():
		return u.Machine + " did not confirm this message. The app checks when " + u.Machine + " connects."
	case u.State == sendUnsure:
		return "Checking that " + u.Machine + " has this message"
	case !m.Up():
		return "Waits until " + u.Machine + " connects"
	case u.State == sendWaits && u.Why != "":
		return u.Why
	case !first:
		return "Waits for the message above"
	case u.Starts && !u.listed(m.State):
		return "Waits until " + u.Title + " has started"
	}
	if words := a.carryWords(u); words != "" {
		return words
	}
	return "Not sent yet. The app tries again."
}
