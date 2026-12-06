package phone

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type hold struct{ since, expires int64 }

func holdKey(machine, id string) string { return machine + "\x00" + id }

func (a *App) noteHolds() {
	if a.holds == nil {
		a.holds = map[string]hold{}
	}
	open := map[string]bool{}
	for _, m := range a.snap.Machines {
		for i := range m.State.Items {
			it := &m.State.Items[i]
			k := holdKey(m.Name, it.ID)
			open[k] = true
			if appui.Answerable(it) && it.Expires > 0 {
				a.holds[k] = hold{since: it.Since, expires: it.Expires}
			}
		}
	}
	for k := range a.holds {
		if !open[k] {
			delete(a.holds, k)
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
	if !ok {
		return ""
	}
	if a.now().UnixNano() >= h.expires-int64(2*time.Second) {
		mins := max(1, int((time.Duration(h.expires-h.since)+30*time.Second)/time.Minute))
		return "No answer in " + plural(mins, "minute", "minutes") + ". Answer in the pane."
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
