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
	sendAgain = 5 * time.Second
	// sureFor is how long the app itself asks a machine again for a message that
	// it did not confirm. A machine knows the last messages of a device only, so
	// after that the person decides.
	sureFor     = 10 * time.Minute
	maxPictures = 8
	// maxMessage is the longest message that a queue takes, and pictureRoom
	// what the name of one picture takes of it.
	maxMessage  = 16 << 10
	pictureRoom = 280
)

// sends is what the app knows about messages on their way. The main thread
// alone reads and writes it.
type sends struct {
	// after is when to try a message again, by its id.
	after map[string]time.Time
	wake  func()
	// texts are the whole messages that wait in the queue of a machine, and
	// kept counts them.
	texts map[queuedKey]queuedText
	kept  int
	// carry has the messages whose files are on their way, by their id.
	carry map[string]carryStep
	// gen goes up each time a machine took a message.
	gen int
}

var (
	errNoText   = errors.New("Type a message first.")
	errTooLong  = errors.New("The message is too long. Shorten it and try again.")
	errNotSaved = errors.New("Not sent: the device cannot save the message. Free some space and try again.")
)

// message is what the person sends to an agent.
type message struct {
	Text     string
	Images   [][]byte
	Files    []sentFile
	Comments []replyComment
	// Starts is set for the first message of a new agent. It waits until the
	// machine lists the agent.
	Starts bool
	// Draft is the draft on this device that this message is, or empty.
	Draft string
	// ID is the id of the message, or empty for a new one.
	ID string
}

// send keeps m on the device and sends it to the agent at r as soon as its
// machine can take it. Call it on the main thread. An error is for the person.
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
	to := a.sawAgent(r)
	u := Unsent{ID: cmp.Or(m.ID, "phone-"+rand.Text()), Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: cmp.Or(to.Harness, r.Harness), Talk: to.AgentSessionID,
		Text: m.Text, Images: m.Images, Files: m.Files, Comments: m.Comments, Starts: m.Starts, At: a.now().UnixNano(), State: sendWaits, Mail: cmp.Or(to.Harness, r.Harness) == ""}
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

// sendOnce sends a message again that the person decided on, after a machine
// refused it or did not confirm it.
func (a *App) sendOnce(id string) {
	_ = a.out.change(id, func(u *Unsent) {
		if u.State == sendAsks || u.State == sendRefused {
			u.State, u.Why, u.Daemon = sendWaits, "", ""
		}
	})
	a.redraw()
}

// sendAnyway sends a message to the agent that is in the pane now, after the
// person saw that the one it was for left.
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

// forOther reports whether the pane of u has surely another agent than the one
// that u is for. Mail can be for a pane without an agent.
func (u Unsent) forOther(m *Machine) bool {
	now := agentAt(m, u.route())
	return u.to().Other(now) || u.Harness == "" && now.Harness != ""
}

// unsentFor are the messages for the agent at r that its machine did not take
// yet, the oldest first. A binding that reads them calls App.on first.
func (a *App) unsentFor(r Route) []Unsent {
	k := r.key()
	return slices.DeleteFunc(a.out.all(), func(u Unsent) bool { return u.key() != k })
}

// pump sends the first message of each agent whose machine is connected. The
// others of that agent wait for it.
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
		if m == nil || !m.Up() || a.out.held(u.ID) || u.State != sendWaits && u.State != sendUnsure {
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

// stays reports whether u waits for the person, and no other message for it.
func (u Unsent) stays() bool { return u.State == sendRefused || u.State == sendOther }

// whenOther is the state of u when another agent is in its pane. The first one
// can have a message that the machine did not confirm.
func (u Unsent) whenOther() sendState {
	if u.State == sendUnsure {
		return sendAsks
	}
	return sendOther
}

func (u Unsent) listed(st appui.State) bool {
	return appui.StartedAgent{Session: u.Session, Window: u.Window}.Listed(st)
}

// noRoom says why a message waits on a device that cannot save.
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
		tried, u.Daemon = true, daemon
		return a.out.change(u.ID, func(u *Unsent) { u.Daemon, u.SentAt = daemon, time.Now().UnixNano() })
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
			if why := a.checkPictures(u.route()); why != "" {
				a.later(func() { a.pictureRefused(u, why) })
				return
			}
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
			a.keepText(u.route(), u.Daemon, id, u.whole())
		}
		a.endFiles(u)
		if r, over := a.peekTop(); !u.Starts && (!over || r.key() != u.key()) && a.note.Peek().act == "" {
			words := "Queued for " + u.Title
			if u.Mail {
				words = "Sent to " + u.Title
			}
			a.say(words, nil)
		}
	case errors.Is(err, dc.ErrOtherDaemon):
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

// checkPictures says why the agent at r cannot take pictures, or "". It asks
// the machine, so call it on a goroutine.
func (a *App) checkPictures(r Route) string {
	var out struct{ Images bool }
	err := a.B.Call(r.Machine, "queue-prompt", map[string]any{"session": r.Session, "window": r.Window, "check_images": true}, &out)
	if err == nil && out.Images {
		return ""
	}
	if dc.VerbErrCode(err) == "forbidden" {
		return r.Machine + " blocks pictures. Allow files and write access for this device."
	}
	if ve, ok := errors.AsType[*dc.VerbCallError](err); ok && ve.Hint != nil && ve.Hint.Param == "parts" {
		return "This agent cannot take pictures. Remove them to send text."
	}
	return "This machine cannot confirm picture support. Check the connection and the tuios version."
}

// unsentWhy says why u is not sent yet. first is set for the first message of
// its agent.
func (a *App) unsentWhy(u Unsent, first bool) string {
	m := a.machineOf(u.Machine)
	switch {
	case u.State == sendGoing:
		return "Sending"
	case u.State == sendRefused:
		return "Not sent. " + u.Why
	case u.State == sendOther:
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
