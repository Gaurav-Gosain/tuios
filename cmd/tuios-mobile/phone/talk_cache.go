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

type savedTalk struct {
	Machine, Session, Window, Title, Harness string
	AgentSessionID                           string `json:",omitempty"`
	Lines                                    []savedLine
	used                                     uint64
}
type savedLine struct {
	ID, Role, Text string
	By             string `json:",omitempty"`
	At             int64
	Truncated      bool
}

func (s savedTalk) route() Route {
	return Route{Kind: routeTalk, Machine: s.Machine, Session: s.Session, Window: s.Window, Title: s.Title, Harness: s.Harness}
}

func (a *App) loadTalks() {
	if a.savedTalks != nil || a.Hooks.Kept == nil {
		return
	}
	a.savedTalks = []savedTalk{}
	data := a.Hooks.Kept(keptTalks)
	var saved []savedTalk
	if len(data) <= maxSavedBytes && json.Unmarshal(data, &saved) == nil && len(saved) > 0 && len(saved) <= maxSavedTalks {
		a.savedTalks = saved
	}
}

func (a *App) savedIndex(r Route) int {
	a.loadTalks()
	return slices.IndexFunc(a.savedTalks, func(s savedTalk) bool {
		return s.Machine == r.Machine && s.Session == r.Session && s.Window == r.Window
	})
}

func (a *App) restoreTalk(t *talk) {
	i := a.savedIndex(t.r)
	if i < 0 {
		return
	}
	var p appui.Page
	for _, l := range a.savedTalks[i].Lines {
		p.Entries = append(p.Entries, appui.Entry{ID: l.ID, Role: l.Role, Kind: transcriptview.KindText, Text: l.Text, By: l.By, At: l.At, Truncated: l.Truncated})
	}
	t.conv.Take(p)
	t.saved = true
	s := a.savedTalks[i]
	t.seen = dc.Expect{Harness: s.Harness, AgentSessionID: s.AgentSessionID}
}

func (a *App) promoteTalk(r Route) {
	i := a.savedIndex(r)
	if i < 0 {
		return
	}
	a.savedTalks[i].used = a.talkUses
	if i > 0 {
		s := a.savedTalks[i]
		copy(a.savedTalks[1:i+1], a.savedTalks[:i])
		a.savedTalks[0] = s
		a.talksDirty = true
		a.redraw()
	}
}

func (a *App) saveTalk(t *talk) {
	if a.Hooks.Keep == nil || t.conv.Loaded() && t.seen != a.sawAgent(t.r) {
		return
	}
	r := t.r
	i := a.savedIndex(r)
	s := savedTalk{Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: t.seen.Harness, AgentSessionID: t.seen.AgentSessionID}
	entries := t.conv.Entries
	for _, e := range entries[max(0, len(entries)-appui.TranscriptPage):] {
		if e.Kind != transcriptview.KindText || e.Image != nil || e.Role != transcriptview.RoleUser && e.Role != transcriptview.RoleAssistant || strings.TrimSpace(e.Text) == "" {
			continue
		}
		s.Lines = append(s.Lines, savedLine{e.ID, e.Role, e.Text, e.By, e.At, e.Truncated})
	}
	if i >= 0 {
		old := &a.savedTalks[i]
		if i == 0 && !a.talksDirty && !a.talkSaveFailed && len(s.Lines) > 0 && old.Title == s.Title && old.Harness == s.Harness && old.AgentSessionID == s.AgentSessionID && slices.Equal(old.Lines, s.Lines) {
			old.used = t.used
			return
		}
		a.savedTalks = slices.Delete(a.savedTalks, i, i+1)
	}
	if len(s.Lines) != 0 {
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
	a.talkSaveFailed = a.Hooks.Keep(keptTalks, append(data, ']')) != nil
	if a.talkSaveFailed && a.talkWarningAt == 0 {
		a.talkWarningAt = len(a.pending) + 1
	}
}

func (a *App) advanceTalkWarning() {
	if a.talkWarningAt == 0 {
		return
	}
	a.talkWarningAt--
	if a.talkWarningAt == 0 {
		a.say("The device cannot save conversations. Free some space and try again.", nil)
	}
}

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

func (a *App) forgetTalks(machine string) {
	a.loadTalks()
	for k, t := range a.talks {
		if t.r.Machine == machine {
			delete(a.talks, k)
		}
	}
	a.savedTalks = slices.DeleteFunc(a.savedTalks, func(s savedTalk) bool { return s.Machine == machine })
	a.writeTalks()
}

func (a *App) syncTalks() {
	a.loadTalks()
	if a.talksDirty {
		a.writeTalks()
	}
	cloned := false
	for i, m := range a.snap.Machines {
		if m.State.AgentsDisabled || m.Up() || m.State.Up {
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
			agents = append(agents, dc.Agent{Session: s.Session, Window: s.Window, Name: s.Title, Harness: s.Harness, AgentSessionID: s.AgentSessionID, State: dc.AgentIdle})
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
