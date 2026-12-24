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
	// round makes a read that is late give its place to a newer one.
	round int
}

// followQueue reads the queue of the agent while its page shows.
func (a *App) followQueue(t *talk) {
	type need struct {
		on  bool
		gen int
	}
	ui.Watch(func() need {
		a.on()
		ag := a.rowAt(t.r).Agent
		return need{ag != nil && ag.Harness != "" && a.isUp(t.r.Machine) && a.onTop(t.r) && !a.away.Get(), a.sends.gen}
	}, func(n, _ need) {
		t.queue.round++
		if n.on {
			a.readQueue(t, t.queue.round)
		}
	})
	ui.OnCleanup(func() { t.queue.round++ })
}

func (a *App) readQueue(t *talk, round int) {
	r, gen := t.r, a.sends.gen
	go func() {
		list, err := a.B.Queued(r.Machine, r.Session, r.Window)
		a.soon(func() {
			if t.queue.round != round {
				return
			}
			if err == nil {
				if gen == a.sends.gen {
					a.dropTexts(r, list)
				}
				if !slices.Equal(list, t.queue.list) {
					a.change(func() { t.queue.list = list })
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

// unqueue takes a message out of the queue of the machine and gives its text
// back. With now the text goes to the agent at once. The app does it only with
// the whole text in hand, and never drops the last copy of it.
func (a *App) unqueue(t *talk, id string, now bool) {
	r := t.r
	i := slices.IndexFunc(t.queue.list, func(q Queued) bool { return q.ID == id })
	if t.queue.busy != "" || i < 0 {
		return
	}
	text := a.textOf(r, t.queue.list[i])
	if text == "" {
		return
	}
	a.change(func() { t.queue.busy = id })
	key := talkDraft + r.key()
	draft := a.draft(key)
	a.flying[key] = text
	a.keepDrafts()
	go func() {
		out, err := a.cancelQueued(r, id)
		if out == queueLeft && now {
			err = a.B.SendNow(r.Machine, r.Session, r.Window, text)
		}
		a.later(func() {
			a.unqueued(t, id, out)
			delete(a.flying, key)
			words := "Not sent. Your text is in the message box."
			back := out != queueStays
			switch {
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
			a.say(words, nil)
		})
	}()
}

// deleteQueued drops a message whose whole text the app does not have.
func (a *App) deleteQueued(t *talk, id string) {
	a.askSure("Delete this message?", "The app has only the start of it, so it cannot give the message back.", "Delete", func() {
		out, err := a.cancelQueued(t.r, id)
		a.later(func() {
			a.unqueued(t, id, out)
			switch out {
			case queueLeft:
				a.say("Message deleted", nil)
			case queueUnsure:
				a.say(t.r.Machine+" did not confirm. Look at the terminal: the agent can have the message.", nil)
			default:
				a.say("The queue did not change: "+refusedWords(t.r.Machine, "write", err), nil)
			}
		})
	})
}

func (a *App) unqueued(t *talk, id string, out queueOut) {
	t.queue.busy = ""
	if out != queueLeft {
		return
	}
	t.queue.list = slices.DeleteFunc(slices.Clone(t.queue.list), func(q Queued) bool { return q.ID == id })
	delete(a.sends.texts, queuedKey{t.r.key(), id})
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

// cancelQueued takes a message out of the queue of the agent at r. When the
// answer is lost it looks whether the message is still there. Call it on a
// goroutine.
func (a *App) cancelQueued(r Route, id string) (queueOut, error) {
	err := a.B.Unqueue(r.Machine, r.Session, r.Window, id)
	switch {
	case err == nil:
		return queueLeft, nil
	case dc.VerbNotSent(err), dc.VerbErrCode(err) != "", errors.Is(err, dc.ErrNotPerson):
		return queueStays, err
	}
	list, lost := a.B.Queued(r.Machine, r.Session, r.Window)
	if lost == nil && slices.ContainsFunc(list, func(q Queued) bool { return q.ID == id }) {
		return queueStays, err
	}
	return queueUnsure, err
}

// waiting is a message that the agent did not get yet: in the queue of its
// machine, or still on this device.
type waiting struct {
	id, text, why string
	pictures      int
	here          bool
	first, asks   bool
	still         bool
	// whole says that the app has the whole text, and now that it can go to
	// the agent at once.
	whole, now bool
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
	row := a.rowAt(t.r)
	asks := waitsForAnswer(row.Item)
	if a.isUp(t.r.Machine) {
		for _, q := range t.queue.list {
			whole := a.textOf(t.r, q)
			out = append(out, waiting{id: q.ID, text: cmp.Or(whole, strings.TrimSpace(q.Preview)), why: queuedWhy(q.State, asks), still: q.State == "delivering" || t.queue.busy == q.ID, whole: whole != "", now: whole != "" && !asks})
		}
	}
	first := true
	for _, u := range a.unsentFor(t.r) {
		w := waiting{id: u.ID, text: u.message(), why: a.unsentWhy(u, first), pictures: len(u.Images), here: true, first: first, asks: u.State == sendAsks || u.State == sendRefused, still: u.State == sendGoing}
		first = first && u.State == sendRefused
		out = append(out, w)
	}
	return out
}

// waitingRows are the messages that wait, over the message box.
func (a *App) waitingRows(t *talk) {
	list := ui.NewMemoFunc(func() []waiting {
		a.on()
		return a.waitingFor(t)
	}, slices.Equal)
	size := ui.Current().Size()
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		column(s.Gap(8), s.PaddingTop(8)).Children(func() {
			txt(func() string { return plural(len(list.Get()), "message waits", "messages wait") }, font.Small, tone.Text2).Style(s.PaddingX(8))
			ui.ScrollView().Style(columnStyle, s.Gap(8), s.MaxHeight(func() s.Length { return s.Px(max(132, size.Get().Height*0.3)) })).Children(func() {
				ui.For(list, func(w waiting) string { return w.id }, func(w waiting) { a.waitingRow(t, w) })
			})
		})
	})
}

func (a *App) waitingRow(t *talk, w waiting) {
	column(s.NoShrink(true), s.Padding(12, 8, 4, 16), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well)).Children(func() {
		if w.pictures > 0 {
			txt(plural(w.pictures, "picture", "pictures"), font.Small, tone.Text2)
		}
		if w.text != "" {
			txt(w.text, font.Line, tone.Text).Style(s.MaxLines(3), s.PaddingRight(4))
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
					button(word, k, fn).Label(word+": "+oneLine(w.text, 80)).Style(s.MinHeight(touch), s.Padding(8, 14))
				}
				if !w.here {
					if !w.whole {
						do("Delete from queue", lookQuiet, func() { a.deleteQueued(t, w.id) })
						return
					}
					do("Take back", lookQuiet, func() { a.unqueue(t, w.id, false) })
					if w.now {
						do("Send now", lookPlain, func() { a.unqueue(t, w.id, true) })
					}
					return
				}
				do("Delete", lookQuiet, func() { a.dropUnsent(w.id) })
				if w.pictures == 0 {
					do("Edit", lookQuiet, func() { a.editUnsent(t, w.id) })
				}
				if w.asks {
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
		return
	}
	a.notGiven(u, true)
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
	if u, ok := a.out.take(id); ok {
		a.notGiven(u, true)
		d := a.draft(talkDraft + t.r.key())
		d.Set(joinWords(u.message(), d.Peek()))
		a.keepDrafts()
		a.change(func() {})
		t.focus.Update(func(n int) int { return n + 1 })
	}
}
