package main

import (
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	followGrace = 2 * time.Minute
	followLost  = 15 * time.Minute
	cardGap     = 10 * time.Second
)

type cardTray interface {
	Start(c livecard.Card) error
	Update(c livecard.Card) error
	End(last *livecard.Card) error
}

type systemCard struct{}

func (systemCard) Start(c livecard.Card) error   { return livecard.Start(c) }
func (systemCard) Update(c livecard.Card) error  { return livecard.Update(c) }
func (systemCard) End(last *livecard.Card) error { return livecard.End(last) }

type follower struct {
	b  phone.Backend
	ui interface {
		LooksAt(machine, session, window string) bool
	}
	card cardTray
	on   func() bool
	rule func() phone.LockRule
	hold func(bool)
	// early starts the card while the app is on the screen, because iOS starts
	// none for an app that left it. The card stays until the work ends.
	early bool

	grace, gap, lost time.Duration

	mu      sync.Mutex
	away    bool
	keys    map[phone.AgentKey]bool
	open    phone.AgentKey
	running bool
	refused bool
	shown   livecard.Card
	shownAt time.Time
	idle    time.Time
	heard   time.Time
	timer   *time.Timer
	due     time.Time
}

func newFollower(b phone.Backend, ui interface {
	LooksAt(machine, session, window string) bool
}, card cardTray, on func() bool, rule func() phone.LockRule, hold func(bool)) *follower {
	return &follower{b: b, ui: ui, card: card, on: on, rule: rule, hold: hold, away: true, grace: followGrace, gap: cardGap, lost: followLost, keys: map[phone.AgentKey]bool{}}
}

func (f *follower) setAway(away bool) {
	f.mu.Lock()
	f.away, f.refused = away, false
	log.Printf("live card: away %v, %d agents to follow", away, len(f.keys))
	if f.early && f.running {
		f.hold(away)
	}
	f.mu.Unlock()
	f.sync()
}

func (f *follower) answered(r phone.Row) {
	if r.Window() == "" {
		return
	}
	f.mu.Lock()
	f.keys[phone.AgentKey{Machine: r.Machine, Session: r.Session(), Window: r.Window()}] = true
	f.refused = false
	f.mu.Unlock()
	f.sync()
}

func (f *follower) hide() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.keys)
	f.endLocked(nil)
}

func (f *follower) opens() phone.AgentKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open
}

func (f *follower) sync() {
	f.mu.Lock()
	defer f.mu.Unlock()
	ms := f.b.Snapshot().Machines
	if !f.away {
		f.lookLocked(ms)
		if !f.early {
			f.endLocked(nil)
			return
		}
	}
	if !f.on() {
		f.endLocked(nil)
		return
	}
	c := phone.LiveCardOf(ms, slices.Collect(maps.Keys(f.keys)), livecard.Lines(), time.Local)
	next := cardOf(c, f.rule())
	empty := c.Working+c.Needs+c.Ended == 0
	if f.running && f.lostLocked(ms) {
		if empty {
			f.endLocked(nil)
		} else {
			f.endLocked(&next)
		}
		return
	}
	if f.running && empty && !allFresh(ms) {
		return
	}
	if !f.away && c.Working+c.Needs == 0 {
		f.endLocked(nil)
		return
	}
	works := c.Working > 0
	if works && c.Quiet != 0 {
		if left := appui.QuietMost - time.Since(time.Unix(0, c.Quiet)); left > 0 {
			f.againLocked(left)
		} else {
			works = false
		}
	}
	if works {
		f.idle = time.Time{}
	} else if f.running && f.idle.IsZero() {
		f.idle = time.Now()
	}
	if !f.running {
		if !works || f.refused {
			return
		}
		if err := f.card.Start(next); err != nil {
			log.Printf("live card: %v", err)
			f.refused = true
			return
		}
		log.Printf("live card: %s", next.Mood)
		f.running = true
		f.hold(f.away)
		f.shown, f.shownAt, f.heard, f.open = next, time.Now(), time.Now(), c.Open
		return
	}
	f.open = c.Open
	if !works {
		if left := f.grace - time.Since(f.idle); left > 0 {
			f.againLocked(left)
		} else {
			var last *livecard.Card
			if c.Needs == 0 && c.Ended+c.Working > 0 {
				last = &next
			}
			f.endLocked(last)
			return
		}
	}
	next.Urgent = next.Title != f.shown.Title
	if was := f.shown; next == was || next.Title == was.Title && next.Body == was.Body && next.Short == was.Short && next.Hidden == was.Hidden {
		return
	}
	if left := f.gap - time.Since(f.shownAt); left > 0 && !next.Urgent {
		f.againLocked(left)
		return
	}
	if err := f.card.Update(next); err != nil {
		log.Printf("live card: %v", err)
	} else if next.Mood != f.shown.Mood {
		log.Printf("live card: %s", next.Mood)
	}
	f.shown, f.shownAt = next, time.Now()
}

func (f *follower) lookLocked(ms []phone.Machine) {
	for _, m := range ms {
		if !m.State.Fresh() {
			continue
		}
		works := map[phone.AgentKey]bool{}
		for _, ag := range m.State.Agents {
			k := phone.AgentKey{Machine: m.Name, Session: ag.Session, Window: ag.Window}
			if ag.Host != "" || !phone.Follows(ag) {
				continue
			}
			works[k] = true
			if ag.State == dc.AgentWorking && f.ui.LooksAt(k.Machine, k.Session, k.Window) {
				f.keys[k] = true
			}
		}
		maps.DeleteFunc(f.keys, func(k phone.AgentKey, _ bool) bool { return k.Machine == m.Name && !works[k] })
	}
}

func (f *follower) lostLocked(ms []phone.Machine) bool {
	for _, m := range ms {
		if !m.State.Fresh() {
			continue
		}
		for k := range f.keys {
			if k.Machine == m.Name {
				f.heard = time.Now()
				return false
			}
		}
	}
	left := f.lost - time.Since(f.heard)
	if left > 0 {
		f.againLocked(left)
	}
	return left <= 0
}

func allFresh(ms []phone.Machine) bool {
	return !slices.ContainsFunc(ms, func(m phone.Machine) bool { return !m.State.Fresh() })
}

func (f *follower) againLocked(d time.Duration) {
	if left := time.Until(f.due); f.timer != nil && left > 0 && left <= d {
		return
	}
	if f.timer != nil {
		f.timer.Stop()
	}
	f.due = time.Now().Add(d)
	f.timer = time.AfterFunc(d, f.sync)
}

func (f *follower) endLocked(last *livecard.Card) {
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.idle = time.Time{}
	if !f.running {
		return
	}
	f.running = false
	if err := f.card.End(last); err != nil {
		log.Printf("live card: %v", err)
	} else {
		log.Printf("live card: off")
	}
	f.hold(false)
}

func cardOf(c phone.LiveCard, rule phone.LockRule) livecard.Card {
	out := livecard.Card{Title: c.Title, Body: c.Body, Short: c.Short, Chip: c.Chip, Mood: c.Mood, Since: c.Since / int64(time.Millisecond)}
	switch rule.Show {
	case phone.LockFull:
		out.Short = c.Body
	case phone.LockNothing:
		out.Hidden = true
	}
	return out
}
