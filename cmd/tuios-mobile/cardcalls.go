package main

import (
	"log"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// cardCalls keeps which agents the live card shows and for which questions it
// called the person. Only holds is for another goroutine: the notifier asks it
// while it holds its own lock.
type cardCalls struct {
	told  map[string]bool
	shows atomic.Pointer[[]phone.AgentKey]
	// moved runs after a change of what holds says.
	moved func()
}

func (k *cardCalls) holds(key phone.AgentKey) bool {
	now := k.shows.Load()
	return now != nil && slices.Contains(*now, key)
}

func (k *cardCalls) publish(running bool, followed map[phone.AgentKey]bool, shown []phone.AgentKey) {
	keys := shown
	if !running {
		keys = nil
	} else if len(followed) <= livecard.MostAgents {
		keys = slices.Collect(maps.Keys(followed))
	}
	was := k.shows.Swap(&keys)
	same := was == nil && len(keys) == 0 || was != nil && len(*was) == len(keys) && !slices.ContainsFunc(keys, func(key phone.AgentKey) bool { return !slices.Contains(*was, key) })
	if !same && k.moved != nil {
		go k.moved()
	}
}

// call is the alert for the questions of next that nobody heard of yet. saw
// tells them apart from those that the person has on the screen. It is nil while
// the app is away.
func (k *cardCalls) call(c phone.LiveCard, next livecard.Card, saw func(machine, session, window string) bool) (call *livecard.Alert, items []string) {
	open := map[string]bool{}
	for i, a := range next.Agents {
		if a.State != livecard.Needs || a.Ask == nil || a.Ask.Item == "" || a.Ask.Note != "" {
			continue
		}
		item := a.Ask.Item
		open[item] = true
		switch key := c.Keys[i]; {
		case k.told[item]:
		case saw != nil:
			k.told[item] = saw(key.Machine, key.Session, key.Window)
		default:
			items = append(items, item)
			if call == nil {
				call = &livecard.Alert{Title: a.Name, Body: a.Ask.Short}
				if next.Full {
					call.Body = a.Ask.Words
				}
			}
		}
	}
	maps.DeleteFunc(k.told, func(item string, _ bool) bool { return !open[item] })
	return call, items
}

func (k *cardCalls) called(items []string) {
	for _, item := range items {
		k.told[item] = true
	}
	if len(items) > 0 {
		log.Printf("live card: calls the person")
	}
}
