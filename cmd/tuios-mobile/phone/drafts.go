package phone

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	keptDrafts  = "drafts"
	draftSettle = 500 * time.Millisecond
	draftRetry  = 5 * time.Second
	talkDraft   = "thread-"
)

func (a *App) loadDrafts() {
	a.drafts, a.flying = map[string]*ui.Signal[string]{}, map[string]string{}
	var kept map[string]string
	if a.Hooks.Kept == nil || json.Unmarshal(a.Hooks.Kept(keptDrafts), &kept) != nil {
		return
	}
	for k, v := range kept {
		a.drafts[k] = ui.NewSignal(v)
	}
}

func (a *App) draft(k string) *ui.Signal[string] {
	if a.drafts[k] == nil {
		a.drafts[k] = ui.NewSignal("")
	}
	return a.drafts[k]
}

func (a *App) keepDrafts() {
	if a.draftsOff != nil {
		a.draftsOff()
	}
	if a.Hooks.Keep == nil {
		return
	}
	a.draftsOff = a.after(draftSettle, func() { a.flushDrafts(draftRetry) })
}

func (a *App) saveDrafts() error {
	if a.Hooks.Keep == nil {
		return nil
	}
	now := map[string]string{}
	for k, d := range a.drafts {
		if v := joinWords(a.flying[k], d.Peek()); strings.TrimSpace(v) != "" {
			now[k] = v
		}
	}
	data, err := json.Marshal(now)
	if err != nil {
		return err
	}
	return a.Hooks.Keep(keptDrafts, data)
}

func (a *App) flushDrafts(retry time.Duration) {
	if a.draftsOff != nil {
		a.draftsOff()
		a.draftsOff = nil
	}
	if a.saveDrafts() != nil {
		a.draftsOff = a.after(retry, func() { a.flushDrafts(min(2*retry, time.Minute)) })
	}
}

func joinWords(first, then string) string {
	switch {
	case strings.TrimSpace(first) == "":
		return then
	case strings.TrimSpace(then) == "":
		return first
	}
	return first + "\n" + then
}
