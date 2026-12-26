package session

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/google/uuid"
)

var errNewsWaiting = errors.New("TUIOS will check the notices again before delivery.")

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

	o.mu.Lock()
	entry = o.newsEntryLocked(id)
	if entry == nil || entry.News != e.News {
		o.mu.Unlock()
		return nil, errNewsWaiting
	}
	original := e
	entry.News, entry.Params = selected, params
	e = *entry
	requested := o.saveLocked()
	o.mu.Unlock()
	restore := func() {
		if !original.News.Unsent {
			return
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		if pending := o.newsEntryLocked(id); pending != nil && pending.News == selected {
			pending.News, pending.Params = original.News, original.Params
			o.saveLocked()
		}
	}
	if !requested || !o.file.savedBy(time.Now().Add(saveReplyWait)) {
		restore()
		return nil, errors.New("TUIOS could not save the notices. It will retry delivery.")
	}

	params, checked := o.d.currentNews(e)
	if checked == nil {
		return nil, nil
	}
	if params == nil || !slices.Equal(checked.Facts, selected.Facts) {
		restore()
		return nil, errNewsWaiting
	}
	o.mu.Lock()
	entry = o.newsEntryLocked(id)
	active := entry != nil && entry.News == selected
	o.mu.Unlock()
	if !active {
		return nil, errNewsWaiting
	}
	return o.call(e.Host, params)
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
