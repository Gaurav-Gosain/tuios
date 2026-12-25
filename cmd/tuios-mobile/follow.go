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
	updateTries = 3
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

	grace, gap, lost time.Duration

	mu      sync.Mutex
	away    bool
	keys    map[phone.AgentKey]bool
	open    phone.AgentKey
	running bool
	refused bool
	shown   livecard.Card
	shownAt time.Time
	missed  int
	idle    time.Time
	heard   time.Time
	timer   *time.Timer
	due     time.Time
	face    cardFace
	cardCalls
}

func newFollower(b phone.Backend, ui interface {
	LooksAt(machine, session, window string) bool
}, card cardTray, on func() bool, rule func() phone.LockRule, hold func(bool)) *follower {
	return &follower{b: b, ui: ui, card: card, on: on, rule: rule, hold: hold, away: true, grace: followGrace, gap: cardGap, lost: followLost, keys: map[phone.AgentKey]bool{}, cardCalls: cardCalls{told: map[string]bool{}}}
}

func (f *follower) setAway(away bool) {
	f.mu.Lock()
	f.away, f.refused = away, false
	log.Printf("live card: away %v, %d agents to follow", away, len(f.keys))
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
	f.publish(false, nil, nil)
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
	var c phone.LiveCard
	defer func() { f.publish(f.running, f.keys, c.Keys) }()
	if !f.away {
		f.lookLocked(ms)
		f.endLocked(nil)
		return
	}
	if !f.on() {
		f.endLocked(nil)
		return
	}
	var next livecard.Card
	c, next = f.face.card(ms, slices.Collect(maps.Keys(f.keys)), f.rule())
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
		call, items := f.call(c, next, nil)
		next.Alert = call
		if err := f.card.Start(next); err != nil {
			log.Printf("live card: %v", err)
			f.refused = true
			return
		}
		next.Alert = nil
		f.called(items)
		log.Printf("live card: %s", next.Mood)
		f.running = true
		f.hold(true)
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
	call, items := f.call(c, next, nil)
	if call == nil && sameCard(next, f.shown) {
		return
	}
	if left := f.gap - time.Since(f.shownAt); left > 0 && call == nil && !atOnce(f.shown, next) {
		f.againLocked(left)
		return
	}
	next.Alert = call
	f.called(items)
	err := f.card.Update(next)
	f.shownAt, next.Alert = time.Now(), nil
	if err != nil {
		log.Printf("live card: %v", err)
		if f.missed++; f.missed < updateTries {
			f.againLocked(f.gap)
			return
		}
	} else if next.Mood != f.shown.Mood {
		log.Printf("live card: %s", next.Mood)
	}
	f.shown, f.missed = next, 0
}

func (f *follower) lookLocked(ms []phone.Machine) {
	for _, m := range ms {
		if !m.State.Fresh() {
			continue
		}
		for i := range m.State.Items {
			if it := &m.State.Items[i]; phone.Alerts(it) && f.ui.LooksAt(m.Name, it.Session, it.Window) {
				f.told[askItem(m.Name, it)] = true
			}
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
	f.face.over()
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
