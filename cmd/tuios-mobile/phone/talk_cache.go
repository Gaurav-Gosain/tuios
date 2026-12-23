package phone

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	keptTalks     = "conversations"
	maxSavedTalks = 20
	maxSavedBytes = 2_000_000
)

// Store only visible text and the metadata needed to open the right pane.
// In particular, never persist a transcript cursor: the first live read
// must replace this partial view, including edits, images and tool rows.
type savedTalk struct {
	Machine, Session, Window, Title, Harness string
	Lines                                    []savedLine
	used                                     uint64
}
type savedLine struct {
	ID, Role, Text string
	At             int64
	Truncated      bool
}

func (s savedTalk) route() Route {
	return Route{Kind: routeTalk, Machine: s.Machine, Session: s.Session, Window: s.Window, Title: s.Title, Harness: s.Harness}
}

func (a *App) loadTalks() {
	data := a.Hooks.Kept(keptTalks)
	var saved []savedTalk
	if len(data) <= maxSavedBytes && json.Unmarshal(data, &saved) == nil && len(saved) <= maxSavedTalks {
		a.savedTalks = saved
	}
}

func (a *App) savedIndex(r Route) int {
	return slices.IndexFunc(a.savedTalks, func(s savedTalk) bool {
		return s.Machine == r.Machine && s.Session == r.Session && s.Window == r.Window
	})
}

func (a *App) restoreTalk(t *talk, r Route) {
	i := a.savedIndex(r)
	if i < 0 {
		return
	}
	var p appui.Page
	for _, l := range a.savedTalks[i].Lines {
		p.Entries = append(p.Entries, appui.Entry{ID: l.ID, Role: l.Role, Kind: transcriptview.KindText, Text: l.Text, At: l.At, Truncated: l.Truncated})
	}
	t.conv.Take(p)
	t.saved = true
}

// promoteTalk also covers switching back to a conversation held in memory.
func (a *App) promoteTalk(r Route) {
	i := a.savedIndex(r)
	if i < 0 {
		return
	}
	a.savedTalks[i].used = a.frame
	if i > 0 {
		s := a.savedTalks[i]
		copy(a.savedTalks[1:i+1], a.savedTalks[:i])
		a.savedTalks[0] = s
		// Paint the saved text before encoding and syncing a new order.
		a.talksDirty = true
		a.redraw()
	}
}

func (a *App) saveTalk(t *talk) {
	if a.Hooks.Keep == nil {
		return
	}
	r := t.r
	i := a.savedIndex(r)
	if i >= 0 {
		a.savedTalks = slices.Delete(a.savedTalks, i, i+1)
	}
	s := savedTalk{Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}
	entries := t.conv.Entries
	for _, e := range entries[max(0, len(entries)-appui.TranscriptPage):] {
		if e.Kind != transcriptview.KindText || e.Image != nil || e.Role != transcriptview.RoleUser && e.Role != transcriptview.RoleAssistant || strings.TrimSpace(e.Text) == "" {
			continue
		}
		s.Lines = append(s.Lines, savedLine{e.ID, e.Role, e.Text, e.At, e.Truncated})
	}
	if len(s.Lines) != 0 {
		// The last visit determines the order, even if reads finish out of order.
		s.used = t.used
		i = 0
		for i < len(a.savedTalks) && a.savedTalks[i].used > s.used {
			i++
		}
		a.savedTalks = slices.Insert(a.savedTalks, i, s)
		if len(a.savedTalks) > maxSavedTalks {
			a.savedTalks = slices.Delete(a.savedTalks, maxSavedTalks, len(a.savedTalks))
		}
	} else if i < 0 {
		return
	}
	a.writeTalks()
}

func (a *App) writeTalks() {
	a.talksDirty = false
	if a.Hooks.Keep == nil {
		return
	}
	// Divide the remaining space between conversations. Count encoded
	// bytes so escaping and JSON overhead cannot take the file over budget.
	data := []byte{'['}
	for i := range a.savedTalks {
		budget := (maxSavedBytes-len(data)-1)/(len(a.savedTalks)-i) - 1
		encoded := a.savedTalks[i].fit(budget)
		if len(encoded) == 0 {
			continue
		}
		if len(data) > 1 {
			data = append(data, ',')
		}
		data = append(data, encoded...)
	}
	if err := a.Hooks.Keep(keptTalks, append(data, ']')); err != nil {
		a.toast, a.toastAt = "The device cannot save conversations. Free some space and try again.", a.now()
	}
}

// Keep the latest complete lines. A single oversized reply still has a
// readable preview, ending at a rune boundary.
func (s *savedTalk) fit(budget int) []byte {
	data, _ := json.Marshal(s)
	if len(data) <= budget {
		return data
	}
	cost := len(data)
	drop := 0
	for cost > budget && drop+1 < len(s.Lines) {
		old, _ := json.Marshal(s.Lines[drop])
		cost -= len(old) + 1
		drop++
	}
	s.Lines = slices.Delete(s.Lines, 0, drop)
	if cost > budget {
		if len(s.Lines) == 0 {
			return nil
		}
		line := &s.Lines[0]
		line.Truncated = true
		for cost > budget {
			cut := len(line.Text) / 2
			if cut == 0 {
				return nil
			}
			for cut > 0 && !utf8.RuneStart(line.Text[cut]) {
				cut--
			}
			line.Text = line.Text[:cut]
			data, _ = json.Marshal(s)
			cost = len(data)
		}
		return data
	}
	data, _ = json.Marshal(s)
	return data
}

// Missing machines are unpaired. Drop even in-flight reads by detaching
// their talk pointers. An offline machine remains in the snapshot.
func (a *App) syncTalks() {
	for k, t := range a.talks {
		if a.machineOf(t.r.Machine) == nil {
			delete(a.talks, k)
		}
	}
	n := len(a.savedTalks)
	a.savedTalks = slices.DeleteFunc(a.savedTalks, func(s savedTalk) bool { return a.machineOf(s.Machine) == nil })
	if len(a.savedTalks) != n || a.talksDirty {
		a.writeTalks()
	}
	// Restore the route on cold start even for agents without workers.
	cloned := false
	for i, m := range a.snap.Machines {
		if m.Up() || m.State.Up {
			continue
		}
		agents := m.State.Agents
		for _, s := range a.savedTalks {
			if s.Machine != m.Name || slices.ContainsFunc(agents, func(ag dc.Agent) bool { return ag.Session == s.Session && ag.Window == s.Window }) {
				continue
			}
			if len(agents) == len(m.State.Agents) {
				agents = slices.Clone(agents)
			}
			agents = append(agents, dc.Agent{Session: s.Session, Window: s.Window, Name: s.Title, Harness: s.Harness, State: dc.AgentIdle})
		}
		if len(agents) != len(m.State.Agents) {
			if !cloned {
				a.snap.Machines = slices.Clone(a.snap.Machines)
				cloned = true
			}
			a.snap.Machines[i].State.Agents = agents
		}
	}
}
