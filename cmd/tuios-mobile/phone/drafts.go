package phone

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	keptDrafts   = "drafts"
	draftSettle  = 500 * time.Millisecond
	draftRetry   = 5 * time.Second
	talkDraft    = "thread-"
	boardDraft   = "new-card"
	draftAddress = "\x00recipient-"
	draftFormat  = draftAddress + "v1"
)

type recipient struct {
	window string
	agent  dc.Expect
}

func (to recipient) matches(window string, now dc.Expect) bool {
	return to.window != "" && to.window == window && to.agent == now.Agent()
}

func (a *App) shownRecipient(t *talk) recipient {
	if t.conv.Loaded() {
		return recipient{t.r.Window, t.seen}
	}
	return recipient{t.r.Window, a.sawAgent(t.r)}
}

func (a *App) loadDrafts() {
	a.draftTo = map[*ui.Signal[string]]recipient{}
	a.drafts, a.flying = map[string]*ui.Signal[string]{}, map[string]string{}
	var kept map[string]string
	if a.Hooks.Kept == nil || json.Unmarshal(a.Hooks.Kept(keptDrafts), &kept) != nil {
		return
	}
	_, recorded := kept[draftFormat]
	if kept[boardDraft] != "" {
		var to Target
		if json.Unmarshal([]byte(kept[draftAddress+boardDraft]), &to) == nil {
			a.tasks.addTo = to
		}
	}
	for k, v := range kept {
		if strings.HasPrefix(k, draftAddress) {
			continue
		}
		d := ui.NewSignal(v)
		a.drafts[k] = d
		if strings.HasPrefix(k, talkDraft) || strings.HasPrefix(k, pageDraft) {
			var to recipient
			if parts := strings.Split(kept[draftAddress+k], "\x00"); recorded && len(parts) == 3 {
				to = recipient{parts[0], dc.Expect{Harness: parts[1], AgentSessionID: parts[2]}}
			}
			a.draftTo[d] = to
		}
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
			if k == boardDraft {
				data, err := json.Marshal(a.tasks.addTo)
				if err != nil {
					return err
				}
				now[draftAddress+boardDraft] = string(data)
			}
			if to, ok := a.draftTo[d]; ok {
				now[draftFormat] = ""
				now[draftAddress+k] = to.window + "\x00" + to.agent.Harness + "\x00" + to.agent.AgentSessionID
			}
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
