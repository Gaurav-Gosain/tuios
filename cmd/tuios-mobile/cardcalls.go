package main

import (
	"log"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type cardCalls struct {
	told  map[string]bool
	shows atomic.Pointer[[]phone.AgentKey]
	moved func()
	hush  func(phone.AgentKey) bool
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

func (k *cardCalls) call(c phone.LiveCard, next livecard.Card, saw func(machine, session, window string) bool) (call *livecard.Alert, items []string) {
	open, missed := map[string]bool{}, false
	for i, a := range next.Agents {
		if a.State != livecard.Needs || a.Ask == nil {
			continue
		}
		if a.Ask.Item == "" || a.Ask.Note != "" {
			missed = true
			continue
		}
		item := k.heard(a.Ask.Item)
		open[item] = true
		switch key := c.Keys[i]; {
		case k.told[item]:
		case k.hush != nil && k.hush(key):
			k.told[item] = true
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
	maps.DeleteFunc(k.told, func(item string, _ bool) bool { return !missed && !open[item] })
	return call, items
}

func (k *cardCalls) heard(item string) string {
	name, request := cutRequest(item)
	for old, yes := range k.told {
		if was, asked := cutRequest(old); !yes || was != name || asked == request || asked != "" && request != "" {
			continue
		} else if asked != "" {
			return old
		}
		k.told[item] = true
	}
	return item
}

func cutRequest(item string) (name, request string) {
	if i := strings.LastIndexByte(item, ' '); i >= 0 {
		return item[:i], item[i+1:]
	}
	return item, ""
}

func (k *cardCalls) called(items []string) {
	for _, item := range items {
		k.told[item] = true
	}
	if len(items) > 0 {
		log.Printf("live card: calls the person")
	}
}
