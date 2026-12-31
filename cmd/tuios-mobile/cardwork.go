package main

import (
	"log"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	workGap   = 8 * time.Second
	workRetry = 30 * time.Second
	workPages = 5
)

type cardWork struct {
	b       phone.Backend
	changed func()
	gap     time.Duration

	mu sync.Mutex
	by map[phone.AgentKey]*workRead
}

type workRead struct {
	conv  appui.Conversation
	mark  workMark
	at    time.Time
	wait  time.Duration
	busy  bool
	timer *time.Timer
	now   phone.Work
}

type workMark struct {
	grown                 uint64
	state                 string
	since                 int64
	now                   string
	daemon                string
	harness, conversation string
}

func newCardWork(b phone.Backend, changed func()) *cardWork {
	return &cardWork{b: b, changed: changed, gap: workGap, by: map[phone.AgentKey]*workRead{}}
}

func (w *cardWork) of(ms []phone.Machine, key phone.AgentKey) phone.Work {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.by[key]
	if r == nil {
		r = &workRead{}
		w.by[key] = r
	}
	i := slices.IndexFunc(ms, func(m phone.Machine) bool { return m.Name == key.Machine })
	if i < 0 || !ms[i].State.Fresh() {
		return r.now
	}
	m := ms[i]
	if len(m.Rights.Missing("transcripts")) > 0 {
		if r.timer != nil {
			r.timer.Stop()
		}
		delete(w.by, key)
		return phone.Work{Known: true}
	}
	at := slices.IndexFunc(m.State.Agents, func(a dc.Agent) bool {
		return a.Host == "" && a.Session == key.Session && a.Window == key.Window
	})
	if at < 0 {
		return r.now
	}
	ag := m.State.Agents[at]
	tool, _ := ag.Meta[appui.MetaNow].(string)
	mark := workMark{grown: m.State.Mark(key.Window), state: ag.State, since: ag.StateAt, now: tool, daemon: m.State.Daemon, harness: ag.Harness, conversation: ag.AgentSessionID}
	if r.mark.daemon != mark.daemon || r.mark.harness != mark.harness || r.mark.conversation != mark.conversation {
		if r.timer != nil {
			r.timer.Stop()
		}
		r = &workRead{}
		w.by[key] = r
	}
	if r.busy || mark == r.mark {
		return r.now
	}
	if left := max(w.gap, r.wait) - time.Since(r.at); left > 0 && ag.State == r.mark.state {
		if r.timer == nil {
			r.timer = time.AfterFunc(left, func() {
				w.mu.Lock()
				r.timer = nil
				w.mu.Unlock()
				w.changed()
			})
		}
		return r.now
	}
	r.busy, r.mark, r.at = true, mark, time.Now()
	go w.read(key, r, ag.State != dc.AgentWorking)
	return r.now
}

func (w *cardWork) read(key phone.AgentKey, r *workRead, resting bool) {
	err := w.pages(key, &r.conv, resting)
	w.mu.Lock()
	was := r.now
	r.busy, r.wait = false, 0
	if err != nil {
		if !was.Known {
			log.Printf("live card: no conversation: %v", err)
		}
		r.now.Known, r.wait, r.mark = true, workRetry, workMark{state: r.mark.state, daemon: r.mark.daemon, harness: r.mark.harness, conversation: r.mark.conversation}
	} else {
		r.now = phone.WorkOf(&r.conv, resting)
	}
	w.mu.Unlock()
	w.changed()
}

func (w *cardWork) pages(key phone.AgentKey, c *appui.Conversation, resting bool) error {
	const history = workPages * appui.TranscriptPage
	for i := 0; ; i++ {
		after := c.Cursor()
		if i == workPages || len(c.Entries) >= history {
			after = ""
		}
		p, err := w.b.Transcript(key.Machine, key.Session, key.Window, after, "")
		if err != nil {
			return err
		}
		if after == "" {
			c.Clear()
		}
		c.Take(p)
		if !p.More || after == "" {
			break
		}
		if p.Cursor == "" || p.Cursor == after {
			c.Clear()
		}
	}
	for range workPages {
		if !phone.WorkOf(c, resting).Cut {
			return nil
		}
		p, err := w.b.Transcript(key.Machine, key.Session, key.Window, "", c.Older())
		if err != nil {
			return err
		}
		c.TakeOlder(p)
	}
	return nil
}

func (w *cardWork) forget(keep func(phone.AgentKey) bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for key, r := range w.by {
		if !r.busy && !keep(key) {
			if r.timer != nil {
				r.timer.Stop()
			}
			delete(w.by, key)
		}
	}
}

type cardFace struct {
	work *cardWork
	ask  func(phone.Row) *livecard.Ask
	look func() (look livecard.Look, grey bool)

	pick livecard.Chooser
}

func (c *cardFace) card(ms []phone.Machine, keys []phone.AgentKey, rule phone.LockRule) (phone.LiveCard, livecard.Card) {
	facts := phone.CardFacts{Ask: c.ask}
	if c.work != nil {
		facts.Work = func(k phone.AgentKey) phone.Work { return c.work.of(ms, k) }
	}
	lc := phone.LiveCardOf(ms, keys, livecard.Lines(), time.Local, facts)
	wish, grey := livecard.Automatic, false
	if c.look != nil {
		wish, grey = c.look()
	}
	look := c.pick.Choose(wish, livecard.Card{Agents: lc.Agents, More: lc.More}, lc.Known)
	return lc, lc.Card(look, rule, grey)
}

func (c *cardFace) over() {
	c.pick = livecard.Chooser{}
	if c.work != nil {
		c.work.forget(func(phone.AgentKey) bool { return false })
	}
}

func sameCard(x, y livecard.Card) bool {
	x.Urgent, y.Urgent = false, false
	return reflect.DeepEqual(x, y)
}

func atOnce(was, next livecard.Card) bool {
	note := func(c livecard.Card) (id, words string) {
		if len(c.Agents) > 0 && c.Agents[0].Ask != nil {
			return c.Agents[0].Ask.ID, c.Agents[0].Ask.Note
		}
		return "", ""
	}
	wasID, wasNote := note(was)
	id, words := note(next)
	return next.Title != was.Title || next.Mood != was.Mood || next.Look != was.Look || next.Full != was.Full || next.Grey != was.Grey || next.Hidden != was.Hidden || id != wasID || words != wasNote
}
