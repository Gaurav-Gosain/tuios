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
	sureFor     = 24 * time.Hour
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
	switch {
	case words == "" && len(m.Images) == 0:
		return "", errNoText
	case len(words)+len(m.Images)*pictureRoom > maxMessage:
		return "", errTooLong
	}
	u := Unsent{ID: cmp.Or(m.ID, "phone-"+rand.Text()), Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness,
		Text: m.Text, Images: m.Images, Comments: m.Comments, Starts: m.Starts, At: a.now().UnixNano(), State: sendWaits, Mail: r.Harness == ""}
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
	_ = a.out.change(id, func(u *Unsent) { u.State, u.Why, u.Daemon = sendWaits, "", "" })
	a.redraw()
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
		if held[k] || u.State == sendRefused {
			continue
		}
		held[k] = true
		m := a.machineOf(u.Machine)
		if m == nil || !m.Up() || a.out.held(u.ID) || u.State != sendWaits && u.State != sendUnsure {
			continue
		}
		if u.Starts && !u.listed(m.State) {
			continue
		}
		if u.State == sendUnsure && (u.Mail || u.Daemon == "" || a.now().Sub(time.Unix(0, u.SentAt)) > sureFor) {
			_ = a.out.change(u.ID, func(u *Unsent) { u.State = sendAsks })
			a.redraw()
			continue
		}
		if left := a.sends.after[u.ID].Sub(a.now()); left > 0 {
			if next == 0 || left < next {
				next = left
			}
			continue
		}
		a.sendNow(u)
	}
	if next > 0 && a.after != nil {
		a.sends.wake = a.after(next, a.redraw)
	}
}

func (u Unsent) listed(st appui.State) bool {
	return appui.StartedAgent{Session: u.Session, Window: u.Window}.Listed(st)
}

func (a *App) sendNow(u Unsent) {
	unsure := u.State == sendUnsure
	if a.out.change(u.ID, func(u *Unsent) { u.State, u.Why = sendGoing, "" }) != nil {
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
				err = a.B.Mail(u.Machine, u.Session, u.Window, u.message())
			}
		} else {
			was := u.Daemon
			q := dc.QueuedPrompt{Session: u.Session, Window: u.Window, Text: u.message(), Images: u.Images, ID: u.ID, Sending: going}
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
		_ = a.out.change(u.ID, func(u *Unsent) { u.State, u.Why = st, why })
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
			a.keepText(u.route(), u.Daemon, id, u.message())
		}
		if r, over := a.peekTop(); !u.Starts && (!over || r.key() != u.key()) {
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
	default:
		set(sendRefused, refusedWords(u.Machine, "write", err))
	}
}

func (a *App) pictureRefused(u Unsent, why string) {
	_ = a.out.change(u.ID, func(v *Unsent) {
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
	case !first:
		return "Waits for the message above"
	case u.Starts && !u.listed(m.State):
		return "Waits until " + u.Title + " has started"
	}
	return "Not sent yet. The app tries again."
}
