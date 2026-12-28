package phone

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const queueEvery = 3 * time.Second

// talkQueue is the queue of messages that the machine holds for an agent.
type talkQueue struct {
	list []Queued
	busy string
	// opened is the link that the list came over. A list of an older link
	// shows, and takes no action.
	opened uint64
	// round makes a read that is late give its place to a newer one.
	round int
}

// followQueue reads the queue of the agent while its page shows.
func (a *App) followQueue(t *talk) {
	type need struct {
		on     bool
		gen    int
		opened uint64
	}
	ui.Watch(func() need {
		a.on()
		ag := a.rowAt(t.r).Agent
		return need{ag != nil && ag.Harness != "" && a.isUp(t.r.Machine) && a.onTop(t.r) && !a.away.Get(), a.sends.gen, a.linkOf(t.r.Machine)}
	}, func(n, _ need) {
		t.queue.round++
		if n.on {
			a.readQueue(t, t.queue.round)
		}
	})
	ui.OnCleanup(func() { t.queue.round++ })
}

func (a *App) readQueue(t *talk, round int) {
	r, gen, link := t.r, a.sends.gen, a.linkOf(t.r.Machine)
	go func() {
		list, err := a.B.Queued(Target{Machine: r.Machine, Session: r.Session, Window: r.Window})
		a.soon(func() {
			if t.queue.round != round {
				return
			}
			if err == nil {
				if gen == a.sends.gen {
					a.dropTexts(r, list)
				}
				if link != t.queue.opened || !slices.Equal(list, t.queue.list) {
					a.change(func() { t.queue.list, t.queue.opened = list, link })
				}
			}
			a.after(queueEvery, func() {
				if t.queue.round == round {
					a.readQueue(t, round)
				}
			})
		})
	}()
}

// linkOf names the link to a machine that is up now.
func (a *App) linkOf(machine string) uint64 {
	if m := a.machineOf(machine); m != nil && m.Up() {
		return m.State.Opened + 1
	}
	return 0
}

// queueHas reports whether q, as it showed when the person chose it, is still
// what waits for the agent. A number alone can name another message: each run
// of a daemon counts from one.
func (a *App) queueHas(t *talk, q Queued) bool {
	return t.queue.opened == a.linkOf(t.r.Machine) && slices.ContainsFunc(t.queue.list, func(x Queued) bool { return x.same(q) })
}

const (
	queueMoved = "The queue changed. Nothing is sent or deleted."
	askedFirst = "The agent asks a question. Answer it first."
	notKept    = "The message stays where it is, because the device cannot save it. Free some space and try again."
)

var (
	errMoved = errors.New(queueMoved)
	errAsks  = errors.New(askedFirst)
)

func (a *App) queueTarget(r Route, q Queued) Target {
	t := a.target(r)
	t.Daemon = cmp.Or(q.Daemon, t.Daemon)
	return t
}

// unqueue takes a message out of the queue of the machine and gives its text
// back. With now the text goes to the agent at once. The app does it only with
// the whole text in hand, and never drops the last copy of it.
func (a *App) unqueue(t *talk, q Queued, now bool) {
	r := t.r
	text := a.textOf(r, q)
	switch {
	case t.queue.busy != "":
		return
	case text == "" || !a.queueHas(t, q):
		a.say(queueMoved, nil)
		return
	case now && asksAt(a.machineOf(r.Machine), r):
		a.say(askedFirst, nil)
		return
	}
	key, to := talkDraft+r.key(), a.queueTarget(r, q)
	name, saw := a.nameAt(r), dc.Expect{}
	if now {
		saw = a.sawAgent(r)
		saw.NoQuestion = true
	}
	draft := a.draft(key)
	a.flying[key] = text
	if a.saveDrafts() != nil {
		delete(a.flying, key)
		a.say(notKept, nil)
		return
	}
	a.change(func() { t.queue.busy = q.ID })
	go func() {
		out, err := a.cancelQueued(to, q, saw)
		asked := out == queueLeft && now && asksAt(a.B.Snapshot().machine(r.Machine), r)
		if out == queueLeft && now && !asked {
			if err = errOther(name); !saw.Other(agentAt(a.B.Snapshot().machine(r.Machine), r)) {
				err = a.B.SendNow(to, text, saw)
			}
			asked = isAsked(err)
		}
		a.later(func() {
			a.unqueued(t, q, out)
			delete(a.flying, key)
			words := "Not sent. Your text is in the message box."
			back := out != queueStays
			switch {
			case errors.Is(err, errMoved):
				words = queueMoved
			case isOther(err) && back:
				words = "Not sent. " + agentGone(name) + " Your text is in the message box."
			case isOther(err):
				words = "The queue did not change. " + agentGone(name)
			case asked:
				words = "Not sent: the agent asks a question. Your text is in the message box."
			case errors.Is(err, errAsks):
				words = askedFirst
			case errors.Is(err, dc.ErrOtherDaemon):
				words, back = refusedWords(r.Machine, "write", err)+" Your text is in the message box. Look at the terminal before you send it again.", true
			case out == queueStays:
				words = "The queue did not change: " + refusedWords(r.Machine, "write", err)
			case out == queueUnsure, err != nil && dc.VerbReplyLost(err):
				words = r.Machine + " did not confirm. Your text is in the message box. Look at the terminal before you send it again."
			case err != nil:
				words = "Not sent: " + refusedWords(r.Machine, "write", err) + " Your text is in the message box."
			case now:
				words, back = "Sent to "+a.nameAt(r), false
			}
			if back {
				draft.Set(joinWords(text, draft.Peek()))
			}
			a.keepDrafts()
			if a.tellOld(err) {
				return
			}
			a.say(words, nil)
		})
	}()
}

// deleteQueued drops a message whose whole text the app does not have.
func (a *App) deleteQueued(t *talk, q Queued) {
	if !a.queueHas(t, q) {
		a.say(queueMoved, nil)
		return
	}
	to := a.queueTarget(t.r, q)
	a.askSure("Delete this message?", "The app has only the start of it, so it cannot give the message back.", "Delete", func() {
		out, err := a.cancelQueued(to, q, dc.Expect{})
		a.later(func() {
			a.unqueued(t, q, out)
			switch out {
			case queueLeft:
				a.say("Message deleted", nil)
			case queueUnsure:
				a.say(t.r.Machine+" did not confirm. Look at the terminal: the agent can have the message.", nil)
			default:
				if errors.Is(err, errMoved) {
					a.say(queueMoved, nil)
					return
				}
				if a.tellOld(err) {
					return
				}
				a.say("The queue did not change: "+refusedWords(t.r.Machine, "write", err), nil)
			}
		})
	})
}

func (a *App) unqueued(t *talk, q Queued, out queueOut) {
	t.queue.busy = ""
	if out != queueLeft {
		return
	}
	t.queue.list = slices.DeleteFunc(slices.Clone(t.queue.list), q.same)
	delete(a.sends.texts, queuedKey{t.r.key(), q.ID})
}

// queueOut is what became of a message that the app took out of a queue.
type queueOut int

const (
	queueLeft queueOut = iota
	queueStays
	// queueUnsure is a cancel without an answer, for a message that is not
	// surely in the queue now.
	queueUnsure
)

// cancelQueued takes q out of the queue of the agent at t, after a look that
// the machine still has it under this number. When the answer is lost it looks
// again. The message stays when the pane is not as saw says. Call it on a
// goroutine.
func (a *App) cancelQueued(t Target, q Queued, saw dc.Expect) (queueOut, error) {
	if _, err := a.conditions(t, "cancel-queued"); err != nil {
		return queueStays, err
	}
	list, err := a.B.Queued(t)
	if err != nil {
		return queueStays, err
	}
	if !slices.ContainsFunc(list, q.same) {
		return queueStays, errMoved
	}
	r := Route{Machine: t.Machine, Session: t.Session, Window: t.Window}
	if m := a.B.Snapshot().machine(t.Machine); saw.Other(agentAt(m, r)) {
		return queueStays, errOther("The agent")
	}
	if saw.NoQuestion && asksAt(a.B.Snapshot().machine(t.Machine), r) {
		return queueStays, errAsks
	}
	err = a.B.Unqueue(t, q.ID, saw)
	switch {
	case err == nil:
		return queueLeft, nil
	case isOther(err):
		return queueStays, err
	case dc.VerbErrCode(err) == dc.ErrVerbConditionFailed:
		return queueStays, errAsks
	case dc.VerbNotSent(err), dc.VerbErrCode(err) != "", errors.Is(err, dc.ErrNotPerson), errors.Is(err, dc.ErrOtherDaemon):
		return queueStays, err
	}
	list, lost := a.B.Queued(t)
	if lost == nil && slices.ContainsFunc(list, q.same) {
		return queueStays, err
	}
	return queueUnsure, err
}

// waiting is a message that the agent did not get yet: in the queue of its
// machine, or still on this device.
type waiting struct {
	id, text, why string
	// q is the message in the queue of the machine, when it is there.
	q           Queued
	pictures    int
	files       string
	here        bool
	first, asks bool
	// other is set when the agent that it is for left the terminal.
	other bool
	still bool
	// old is a row from before the link broke.
	old bool
	// whole says that the app has the whole text, and now that it can go to
	// the agent at once.
	whole, now bool
	// retries is set when the files of the message did not get to the machine.
	retries bool
}

func queuedWhy(state string, asks bool) string {
	switch {
	case asks:
		return "Waits until you answer the agent"
	case state == "delivering":
		return "Typing now"
	case state == "stalled":
		return "The agent did not take it"
	}
	return "Waits until the agent stops work"
}

func (a *App) waitingFor(t *talk) []waiting {
	var out []waiting
	asks := asksAt(a.machineOf(t.r.Machine), t.r)
	if link := a.linkOf(t.r.Machine); link != 0 {
		for _, q := range t.queue.list {
			if t.queue.opened != link {
				out = append(out, waiting{id: q.key(), text: cmp.Or(a.textOf(t.r, q), strings.TrimSpace(q.Preview)), why: "Checking the queue", still: true, old: true})
				continue
			}
			whole := a.textOf(t.r, q)
			out = append(out, waiting{id: q.key(), q: q, text: cmp.Or(whole, strings.TrimSpace(q.Preview)), why: queuedWhy(q.State, asks), still: q.State == "delivering" || t.queue.busy == q.ID, whole: whole != "", now: whole != "" && !asks})
		}
	}
	first := true
	a.fs.ver.Get()
	for _, u := range a.unsentFor(t.r) {
		w := waiting{id: u.ID, text: u.message(), why: a.unsentWhy(u, first), pictures: len(u.Images), here: true, first: first, asks: u.State == sendAsks || u.stays(), other: u.State == sendOther, still: u.State == sendGoing}
		if len(u.Files) > 0 {
			w.files = filesWords(u.Files)
			w.retries = u.State == sendRefused && u.needsCopies(a.now())
		}
		first = first && u.stays()
		out = append(out, w)
	}
	return out
}

// waitingRows is one line for the messages that wait, over the message box.
func (a *App) waitingRows(t *talk) {
	list := ui.NewMemoFunc(func() []waiting {
		a.on()
		return a.waitingFor(t)
	}, slices.Equal)
	count := func() string { return plural(len(list.Get()), "message waits", "messages wait") }
	about := func() string {
		all := list.Get()
		if i := slices.IndexFunc(all, func(w waiting) bool { return w.asks }); i >= 0 {
			return oneLine(all[i].why, 120)
		}
		if len(all) == 1 && all[0].here {
			return oneLine(all[0].why, 120)
		}
		if len(all) == 1 {
			return oneLine(all[0].text, 120)
		}
		return ""
	}
	ui.Show(func() bool {
		return len(list.Get()) > 0 && (a.roomOf(t) != roomLeast || !a.keyboardUp())
	}, func() {
		opensLine(count, t.waits, func() {
			ui.Show(func() bool { return slices.ContainsFunc(list.Get(), func(w waiting) bool { return w.asks }) }, needDot)
			txt(count, font.Line, tone.Text).Style(s.SingleLine(true), s.NoShrink(true))
			txt(about, font.Line, tone.Text2).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
	})
}

// waitsSheet shows the messages that wait. It goes with the last of them. The
// conversation of an agent and its messages with others can lie over one another,
// so only the page kind that is on top shows it.
func (a *App) waitsSheet(t *talk, kind routeKind) {
	ui.Show(func() bool { top, ok := a.top(); return ok && top.Kind == kind }, func() { a.waitsPanel(t) })
}

func (a *App) waitsPanel(t *talk) {
	list := ui.NewMemoFunc(func() []waiting {
		a.on()
		return a.waitingFor(t)
	}, slices.Equal)
	ui.Watch(func() bool { return len(list.Get()) == 0 }, func(none, _ bool) {
		if none {
			t.waits.Set(false)
		}
	})
	a.sheet(t.waits, "Messages that wait", 0.86, func() {
		column(s.Gap(12)).Children(func() {
			ui.For(list, func(w waiting) string { return w.id }, func(w waiting) { a.waitingRow(t, w) })
		})
	})
}

func (a *App) waitingRow(t *talk, w waiting) {
	column(s.NoShrink(true), s.Padding(16, 8, 8, 16), s.Gap(4), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well)).Children(func() {
		if w.pictures > 0 {
			txt(plural(w.pictures, "picture", "pictures"), font.Small, tone.Text2)
		}
		if w.files != "" {
			line(w.files, font.Small, tone.Text2)
		}
		if w.text != "" {
			fg := tone.Text
			if w.old {
				fg = tone.Text2
			}
			txt(w.text, font.Line, fg).Style(s.MaxLines(3), s.PaddingRight(4))
		}
		why := func() {
			row(s.Gap(8), s.Align(s.Start), s.Grow(1), s.Basis(0), s.MinWidth(150)).Children(func() {
				if w.asks {
					ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.MarginTop(5), s.Background(tone.Need))
				}
				txt(w.why, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		}
		if w.still {
			row(s.Padding(6, 4, 12, 0)).Children(why)
			return
		}
		row(s.Gap(4), s.Wrap(true), s.Justify(s.End)).Children(func() {
			why()
			row(s.Gap(4), s.Wrap(true), s.Justify(s.End), s.MaxWidth(s.Percent(100))).Children(func() {
				do := func(word string, k look, fn func()) {
					button(word, k, fn).Label(word+": "+oneLine(cmp.Or(w.text, w.files), 80)).Style(s.MinHeight(touch), s.Padding(8, 14))
				}
				if !w.here {
					if !w.whole {
						do("Delete", lookQuiet, func() { a.deleteQueued(t, w.q) })
						return
					}
					do("Take back", lookQuiet, func() { t.waits.Set(false); a.unqueue(t, w.q, false) })
					if w.now {
						do("Send now", lookPlain, func() { t.waits.Set(false); a.unqueue(t, w.q, true) })
					}
					return
				}
				do("Delete", lookQuiet, func() { a.dropUnsent(w.id) })
				if w.other && w.text != "" {
					do("Copy", lookQuiet, func() { a.copy(w.text) })
				}
				if w.pictures == 0 && w.files == "" && !w.other {
					do("Edit", lookQuiet, func() { t.waits.Set(false); a.editUnsent(t, w.id) })
				}
				switch {
				case w.other:
					do("Send anyway", lookPlain, func() { a.sendAnyway(w.id) })
				case w.retries:
					do("Try again", lookPlain, func() { a.sendOnce(w.id) })
				case w.asks:
					do("Send again", lookPlain, func() { a.sendOnce(w.id) })
				}
			})
		})
	})
}

// notGiven notes that the person took the first message of a new agent back, so
// the steps of the start do not speak of it.
func (a *App) notGiven(u Unsent, back bool) {
	if log := a.form.logs[u.key()]; log != nil && u.Starts {
		log.taken = back
	}
}

func (a *App) dropUnsent(id string) {
	u, ok := a.out.take(id)
	if !ok {
		if u.ID != "" {
			a.say(notKept, nil)
		}
		return
	}
	a.notGiven(u, true)
	a.stopFiles(u)
	a.redraw()
	a.say("Message deleted", func() error {
		err := a.out.add(u)
		if err == nil {
			a.later(func() { a.notGiven(u, false) })
		}
		a.redraw()
		return err
	})
}

func (a *App) editUnsent(t *talk, id string) {
	all := a.out.all()
	i := slices.IndexFunc(all, func(u Unsent) bool { return u.ID == id })
	if i < 0 {
		return
	}
	d := a.draft(talkDraft + t.r.key())
	was := d.Peek()
	d.Set(joinWords(all[i].message(), was))
	if a.saveDrafts() != nil {
		d.Set(was)
		a.say(notKept, nil)
		return
	}
	u, ok := a.out.take(id)
	if !ok {
		d.Set(was)
		a.keepDrafts()
		return
	}
	a.notGiven(u, true)
	a.change(func() {})
	t.focus.Update(func(n int) int { return n + 1 })
}
