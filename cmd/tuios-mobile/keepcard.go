package main

import (
	"cmp"
	"encoding/json"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type liveActivity interface {
	Adopt() (bool, error)
	Start(c livecard.Card) error
	Update(c livecard.Card) error
	End(last *livecard.Card) error
}

type systemActivity struct{ systemCard }

func (systemActivity) Adopt() (bool, error) { return livecard.Adopt() }

type cardOwner interface {
	sync()
	setAway(away bool)
	answered(r phone.Row)
	hide()
	opens() phone.AgentKey
}

type keeper struct {
	b  phone.Backend
	ui interface {
		LooksAt(machine, session, window string) bool
	}
	act  liveActivity
	on   func() bool
	rule func() phone.LockRule
	hold func(bool)
	save func([]byte)

	grace, gap time.Duration

	mu      sync.Mutex
	begun   bool
	running bool
	lone    bool
	away    bool
	refused bool
	ended   map[phone.AgentKey]bool
	dropped map[phone.AgentKey]bool
	saved   []phone.AgentKey
	open    phone.AgentKey
	shown   livecard.Card
	shownAt time.Time
	doneAt  time.Time
	timer   *time.Timer
}

func newKeeper(b phone.Backend, ui interface {
	LooksAt(machine, session, window string) bool
}, act liveActivity, on func() bool, rule func() phone.LockRule, hold func(bool), save func([]byte)) *keeper {
	return &keeper{b: b, ui: ui, act: act, on: on, rule: rule, hold: hold, save: save, grace: followGrace, gap: cardGap, ended: map[phone.AgentKey]bool{}, dropped: map[phone.AgentKey]bool{}}
}

func (k *keeper) begin(kept []byte) {
	k.mu.Lock()
	running, err := k.act.Adopt()
	var keys []phone.AgentKey
	_ = json.Unmarshal(kept, &keys)
	if err != nil {
		log.Printf("live card: %v", err)
	}
	if running || err != nil {
		k.saved = keys
		for _, key := range keys {
			k.ended[key] = false
		}
		if len(keys) == 1 {
			k.open = keys[0]
		}
	}
	k.begun, k.running, k.lone = true, running, running && len(keys) == 0
	log.Printf("live card: after the start, running %v with %d agents", running, len(keys))
	k.mu.Unlock()
	k.sync()
}

func (k *keeper) setAway(away bool) {
	k.mu.Lock()
	k.away, k.refused = away, false
	log.Printf("live card: away %v, %d agents, running %v", away, len(k.ended), k.running)
	k.mu.Unlock()
	k.sync()
}

func (k *keeper) answered(r phone.Row) {
	if r.Window() == "" {
		return
	}
	key := phone.AgentKey{Machine: r.Machine, Session: r.Session(), Window: r.Window()}
	k.mu.Lock()
	k.ended[key], k.refused = false, false
	delete(k.dropped, key)
	k.mu.Unlock()
	k.sync()
}

func (k *keeper) hide() {
	k.mu.Lock()
	defer k.mu.Unlock()
	log.Printf("live card: the person took it away")
	for key := range k.ended {
		k.dropped[key] = true
	}
	k.running = false
	k.forgetLocked()
}

func (k *keeper) opens() phone.AgentKey {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.open
}

func (k *keeper) sync() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.begun {
		return
	}
	ms := k.b.Snapshot().Machines
	if len(ms) > 0 {
		k.readLocked(ms)
		k.keepLocked()
	}
	if !k.on() || k.rule().Show == phone.LockNothing {
		k.endLocked("the person turned it off", nil)
		return
	}
	if len(ms) == 0 {
		return
	}
	c := phone.LiveCardOf(ms, slices.Collect(maps.Keys(k.ended)), livecard.Lines(), time.Local)
	next := cardOf(c, k.rule())
	atWork := slices.Contains(slices.Collect(maps.Values(k.ended)), false)
	switch {
	case !k.running:
		if c.Working > 0 && !k.away && !k.refused {
			k.startLocked(c, next)
		}
	case atWork:
		k.doneAt = time.Time{}
		if c.Working+c.Needs+c.Ended > 0 {
			k.open = c.Open
			k.showLocked(next)
		}
	case k.lone:
	case !k.away || len(k.ended) == 0:
		k.endLocked("the work ended", nil)
	default:
		if k.doneAt.IsZero() {
			k.doneAt = time.Now()
		}
		k.open = c.Open
		k.showLocked(next)
		if left := k.grace - time.Since(k.doneAt); left > 0 {
			k.againLocked(left)
		} else {
			k.endLocked("the work ended", &next)
		}
	}
	k.hold(k.running && k.away && atWork)
}

func (k *keeper) readLocked(ms []phone.Machine) {
	there := map[phone.AgentKey]bool{}
	for _, m := range ms {
		if !m.State.Fresh() {
			for key := range k.ended {
				if key.Machine == m.Name {
					there[key] = true
				}
			}
			continue
		}
		for _, ag := range m.State.Agents {
			if ag.Host != "" {
				continue
			}
			key := phone.AgentKey{Machine: m.Name, Session: ag.Session, Window: ag.Window}
			there[key] = true
			if !phone.Follows(ag) && ag.State != dc.AgentUnknown {
				delete(k.dropped, key)
				if _, ok := k.ended[key]; ok {
					k.ended[key] = true
				}
				continue
			}
			_, known := k.ended[key]
			looks := ag.State == dc.AgentWorking && (k.lone || !k.away && k.ui.LooksAt(key.Machine, key.Session, key.Window))
			if known || looks && !k.dropped[key] {
				k.ended[key] = false
			}
		}
	}
	maps.DeleteFunc(k.ended, func(key phone.AgentKey, _ bool) bool { return !there[key] })
	if k.lone && allFresh(ms) {
		k.lone = false
	}
}

func (k *keeper) startLocked(c phone.LiveCard, next livecard.Card) {
	if err := k.act.Start(next); err != nil {
		log.Printf("live card: %v", err)
		k.refused = true
		return
	}
	log.Printf("live card: %s", next.Mood)
	k.running, k.shown, k.shownAt, k.open = true, next, time.Now(), c.Open
}

func (k *keeper) showLocked(next livecard.Card) {
	next.Urgent = next.Title != k.shown.Title
	if was := k.shown; next.Title == was.Title && next.Body == was.Body && next.Short == was.Short && next.Mood == was.Mood {
		return
	}
	if left := k.gap - time.Since(k.shownAt); left > 0 && !next.Urgent {
		k.againLocked(left)
		return
	}
	if err := k.act.Update(next); err != nil {
		log.Printf("live card: %v", err)
	} else if next.Mood != k.shown.Mood {
		log.Printf("live card: %s", next.Mood)
	}
	k.shown, k.shownAt = next, time.Now()
}

func (k *keeper) endLocked(why string, last *livecard.Card) {
	if !k.running {
		return
	}
	log.Printf("live card: off, %s", why)
	if err := k.act.End(last); err != nil {
		log.Printf("live card: %v", err)
	}
	k.running = false
	k.forgetLocked()
}

func (k *keeper) forgetLocked() {
	if k.timer != nil {
		k.timer.Stop()
	}
	clear(k.ended)
	k.lone, k.doneAt, k.shown = false, time.Time{}, livecard.Card{}
	k.keepLocked()
	k.hold(false)
}

func (k *keeper) keepLocked() {
	keys := slices.SortedFunc(maps.Keys(k.ended), func(x, y phone.AgentKey) int {
		return cmp.Or(cmp.Compare(x.Machine, y.Machine), cmp.Compare(x.Session, y.Session), cmp.Compare(x.Window, y.Window))
	})
	if slices.Equal(keys, k.saved) {
		return
	}
	k.saved = keys
	data, _ := json.Marshal(keys)
	k.save(data)
}

func (k *keeper) againLocked(d time.Duration) {
	if k.timer != nil {
		k.timer.Stop()
	}
	k.timer = time.AfterFunc(d, k.sync)
}
