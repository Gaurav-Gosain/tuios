package session

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

func (o *hostOutbox) prepareNews() bool {
	if o == nil {
		return true
	}
	o.mu.Lock()
	var entries []outboxEntry
	for _, e := range o.entries {
		if e.News != nil {
			entries = append(entries, e)
		}
	}
	o.mu.Unlock()
	if len(entries) == 0 {
		return true
	}
	for i := range entries {
		e := &entries[i]
		relay := *e.News
		lead := e.newsLead()
		relay.Facts = sortx.DeleteFunc(slices.Clone(relay.Facts), func(f newsFact) bool {
			if f.State == AgentStateNone {
				return false
			}
			_, _, at, _ := o.d.relayLine(lead, f)
			return at != 0 && o.d.ends.wasTold(lead.reader(), f.Window, at)
		})
		e.News = &relay
		for j := range relay.Facts {
			f := &relay.Facts[j]
			if !finishState(f.State) {
				continue
			}
			s := o.d.sessionHoldingWindow(f.Window)
			if s == nil {
				continue
			}
			w, ok := findWindowState(s.GetState(), f.Window)
			if !ok || w.CompletionSeq != f.Turn {
				continue
			}
			f.Open, _ = o.d.turnEvidence(s, w, f.Open)
		}
		params, checked := o.d.currentNews(*e)
		e.legacyNews = params != nil && checked != nil && !checked.compact && slices.Equal(checked.Facts, relay.Facts) && !slices.ContainsFunc(relay.Facts, func(f newsFact) bool { return f.Deferred })
		if e.legacyNews {
			e.Params = params
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, e := range entries {
		if active := o.newsEntryLocked(e.ID); active != nil {
			active.News, active.Params, active.legacyNews = e.News, e.Params, e.legacyNews
		}
	}
	return o.saveLocked()
}

func (o *hostOutbox) legacyNewsReady() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, e := range o.entries {
		if e.News != nil && !e.legacyNews {
			return false
		}
	}
	return true
}
