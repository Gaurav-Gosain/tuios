package phone

import (
	"encoding/json"
	"maps"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type hold struct {
	Machine string `json:"machine"`
	Since   int64  `json:"since"`
	Expires int64  `json:"expires"`
}

func holdKey(machine, id string) string { return machine + "\x00" + id }

const holdsKept = 24 * time.Hour

func (a *App) noteHolds() {
	if a.holds == nil {
		a.holds = map[string]hold{}
		if a.Hooks.LoadHolds != nil {
			var kept map[string]hold
			if json.Unmarshal(a.Hooks.LoadHolds(), &kept) == nil {
				maps.Copy(a.holds, kept)
			}
		}
	}
	before := maps.Clone(a.holds)
	open := map[string]bool{}
	live := map[string]bool{}
	for _, m := range a.snap.Machines {
		live[m.Name] = !m.State.AgentsDisabled && m.Up()
		for i := range m.State.Items {
			it := &m.State.Items[i]
			k := holdKey(m.Name, it.ID)
			open[k] = true
			if appui.Answerable(it) && it.Expires > 0 {
				a.holds[k] = hold{Machine: m.Name, Since: it.Since, Expires: it.Expires}
			}
		}
	}
	old := a.now().Add(-holdsKept).UnixNano()
	for k, h := range a.holds {
		if (live[h.Machine] && !open[k]) || h.Expires < old {
			delete(a.holds, k)
		}
	}
	if a.Hooks.SaveHolds != nil && !maps.Equal(before, a.holds) {
		if data, err := json.Marshal(a.holds); err == nil {
			a.Hooks.SaveHolds(data)
		}
	}
}

// Ended is why an approval the phone could answer is no longer answerable
// from it, or empty. The computer ends the hold when no one answers in
// time, or when the person turns to the pane: the agent then asks in its
// pane.
func (a *App) Ended(r Row) string {
	if r.Item == nil || r.Item.Kind != dc.AttentionApproval || appui.Answerable(r.Item) {
		return ""
	}
	h, ok := a.holds[holdKey(r.Machine, r.Item.ID)]
	if !ok || h.Since != r.Item.Since {
		return ""
	}
	if a.now().UnixNano() >= h.Expires-int64(2*time.Second) {
		mins := max(1, int((time.Duration(h.Expires-h.Since)+30*time.Second)/time.Minute))
		return "No answer in " + plural(mins, "minute", "minutes") + ". Answer in the terminal."
	}
	return "The agent asks in its pane now. Answer there."
}

func (a *App) liveRow(r Row) (Row, bool) {
	if r.Item == nil {
		return r, true
	}
	for _, m := range a.snap.Machines {
		if m.Name != r.Machine {
			continue
		}
		for i := range m.State.Items {
			if it := m.State.Items[i]; it.ID == r.Item.ID {
				r.Item = &it
				return r, true
			}
		}
	}
	return r, false
}
