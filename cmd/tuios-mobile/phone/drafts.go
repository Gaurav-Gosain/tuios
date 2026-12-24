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

// draft is the text of a box that the person did not send yet, by the key of the
// box. The app keeps it when the page closes and when the app stops. Call
// keepDrafts after each change of it.
func (a *App) draft(k string) *ui.Signal[string] {
	if a.drafts[k] == nil {
		a.drafts[k] = ui.NewSignal("")
	}
	return a.drafts[k]
}

// keepDrafts writes the drafts a moment after the last change.
func (a *App) keepDrafts() {
	if a.draftsOff != nil {
		a.draftsOff()
	}
	if a.Hooks.Keep == nil {
		return
	}
	a.draftsOff = a.after(draftSettle, func() {
		a.draftsOff = nil
		now := map[string]string{}
		for k, d := range a.drafts {
			if v := joinWords(a.flying[k], d.Peek()); strings.TrimSpace(v) != "" {
				now[k] = v
			}
		}
		if data, err := json.Marshal(now); err == nil {
			_ = a.Hooks.Keep(keptDrafts, data)
		}
	})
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
