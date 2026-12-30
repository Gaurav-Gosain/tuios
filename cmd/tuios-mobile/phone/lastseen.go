package phone

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const keptSeen = "seen"

const seenStep = time.Minute

type lastSeen struct{ at, kept map[string]time.Time }

func loadSeen(h Hooks) lastSeen {
	l := lastSeen{at: map[string]time.Time{}, kept: map[string]time.Time{}}
	if h.Kept != nil {
		_ = json.Unmarshal(h.Kept(keptSeen), &l.kept)
		maps.Copy(l.at, l.kept)
	}
	return l
}

func (a *App) noteSeen() {
	l := &a.seenAt
	a.snap.Machines = slices.Clone(a.snap.Machines)
	at, stale := make(map[string]time.Time, len(a.snap.Machines)), false
	for i := range a.snap.Machines {
		m := &a.snap.Machines[i]
		if old := l.at[m.Name]; old.After(m.Seen) {
			m.Seen = old
		}
		if m.Seen.IsZero() {
			continue
		}
		at[m.Name] = m.Seen
		moved := m.Seen.Sub(l.kept[m.Name])
		stale = stale || moved >= seenStep || moved > 0 && !m.Up()
	}
	l.at = at
	if a.post.Load() == nil || a.Hooks.Keep == nil || !stale && len(at) == len(l.kept) {
		return
	}
	if data, err := json.Marshal(at); err == nil && a.Hooks.Keep(keptSeen, data) == nil {
		l.kept = maps.Clone(at)
	}
}

func (a *App) lastSeen(m Machine) string {
	if m.Status.State != dc.TransportDown || m.Seen.IsZero() {
		return ""
	}
	now := a.now()
	seen := m.Seen.In(now.Location())
	switch day := time.DateOnly; seen.Format(day) {
	case now.Format(day):
		return "Last seen " + seen.Format("15:04")
	case now.AddDate(0, 0, -1).Format(day):
		return "Last seen yesterday, " + seen.Format("15:04")
	}
	return "Last seen on " + seen.Format(dayOfYear)
}
