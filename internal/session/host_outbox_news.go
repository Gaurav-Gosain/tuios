package session

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/google/uuid"
)

var errNewsWaiting = errors.New("TUIOS will check the notices again before delivery")

func (o *hostOutbox) newsEntryLocked(id uint64) *outboxEntry {
	for i := range o.entries {
		if o.entries[i].ID == id && o.entries[i].News != nil {
			return &o.entries[i]
		}
	}
	return nil
}

func (o *hostOutbox) sendNews(id uint64) (json.RawMessage, error) {
	o.mu.Lock()
	entry := o.newsEntryLocked(id)
	if entry == nil {
		o.mu.Unlock()
		return nil, nil
	}
	e := *entry
	o.mu.Unlock()

	params, selected := o.d.currentNews(e)
	if params == nil {
		if selected != nil {
			return nil, errNewsWaiting
		}
		return nil, nil
	}

	unsent, attempted := e.News.Unsent, e.News.limits
	deadline := time.Now().Add(saveReplyWait)
	for {
		o.mu.Lock()
		entry = o.newsEntryLocked(id)
		if entry == nil || entry.News != e.News {
			o.mu.Unlock()
			return nil, errNewsWaiting
		}
		selected.limits = attempted
		entry.News, entry.Params = selected, params
		e = *entry
		requested := o.saveLocked()
		o.mu.Unlock()
		if !requested || !o.file.savedBy(deadline) {
			if unsent {
				o.unselectNews(e)
			}
			return nil, errors.New("TUIOS could not save the notices. It will retry delivery")
		}

		raw, checked := o.d.currentNews(e)
		if checked == nil {
			return nil, nil
		}
		if raw != nil && len(checked.Facts) < len(selected.Facts) {
			params, selected = raw, checked
			continue
		}
		if raw == nil || !slices.Equal(checked.Facts, selected.Facts) {
			if unsent {
				o.unselectNews(e)
			}
			return nil, errNewsWaiting
		}
		if !unsent {
			for window, limit := range checked.limits {
				if attempted[window] != limit {
					delete(checked.limits, window)
				}
			}
		}
		o.mu.Lock()
		entry = o.newsEntryLocked(id)
		active := entry != nil && entry.News == selected
		if active {
			entry.News = checked
		}
		o.mu.Unlock()
		if !active {
			return nil, errNewsWaiting
		}
		reply, err := o.call(e.Host, e.Pane, raw)
		if err == nil {
			lead := e.newsLead().key()
			for _, f := range checked.Facts {
				if !f.Deferred {
					o.d.ends.recordLimit(lead, f.Window, checked.limits[f.Window])
				}
			}
		}
		return reply, err
	}
}

func (o *hostOutbox) unselectNews(e outboxEntry) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if entry := o.newsEntryLocked(e.ID); entry != nil && entry.News == e.News {
		relay := *e.News
		relay.Unsent = true
		relay.Facts = slices.Clone(relay.Facts)
		for i := range relay.Facts {
			relay.Facts[i].Deferred = false
		}
		entry.News = &relay
		o.saveLocked()
	}
}

func (e outboxEntry) remainingNews() *outboxEntry {
	if e.News == nil {
		return nil
	}
	rest := &newsRelay{As: e.News.As, Keyed: e.News.Keyed, Unsent: true}
	for _, f := range e.News.Facts {
		if f.Deferred {
			f.Deferred = false
			rest.Facts = append(rest.Facts, f)
		}
	}
	if len(rest.Facts) == 0 {
		return nil
	}
	var fields map[string]json.RawMessage
	if jsonx.Unmarshal(e.Params, &fields) != nil || fields == nil {
		return nil
	}
	delete(fields, "subject")
	delete(fields, "text")
	fields["delivery_id"] = mustJSON(uuid.NewString())
	e.Params = mustJSON(fields)
	e.News = rest
	e.retryAt = time.Time{}
	return &e
}
