package phone

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const keptWorkers = "workers"

type savedRoster struct {
	At     time.Time
	Agents []dc.Agent
}

type workerCache struct {
	saved    map[string]savedRoster
	observed map[string]time.Time
}

// Restore just the rows needed to find a lead and see its counts on a cold
// start. Never restore actionable Inbox items, prompts, mail or task text.
// A live model retains its own snapshot through a connection loss.
func (a *App) rememberWorkers() {
	if a.Hooks.Kept == nil || a.Hooks.Keep == nil {
		return
	}
	cache := &a.roster
	if cache.saved == nil {
		if json.Unmarshal(a.Hooks.Kept(keptWorkers), &cache.saved) != nil || cache.saved == nil {
			cache.saved = map[string]savedRoster{}
		}
	}
	observed := make(map[string]time.Time, len(a.snap.Machines))
	cloned := false
	for i, m := range a.snap.Machines {
		observed[m.Name] = m.State.Refreshed
		if m.Up() || !m.State.Refreshed.IsZero() || len(m.State.Agents) != 0 {
			continue
		}
		if old, ok := cache.saved[m.Name]; ok {
			if !cloned {
				a.snap.Machines = slices.Clone(a.snap.Machines)
				cloned = true
			}
			st := &a.snap.Machines[i].State
			st.Agents, st.Refreshed = old.Agents, old.At
		}
	}
	if cache.observed != nil && maps.Equal(observed, cache.observed) {
		return
	}
	cache.observed = observed
	next := make(map[string]savedRoster)
	// Derive the list across machines before copying any individual row.
	a.reports = directReports(a.snap.Machines)
	keep := map[paneID]bool{}
	for _, m := range a.snap.Machines {
		for i := range m.State.Agents {
			ag := &m.State.Agents[i]
			id := Route{Machine: m.Name, Window: ag.Window}.paneID()
			workers, ok := a.reports[id]
			if !ok || ag.Host != "" || ag.State == "none" && ag.Harness == "" {
				continue
			}
			keep[id] = true
			for _, rows := range workers {
				for _, w := range rows {
					keep[talkRoute(w).paneID()] = true
				}
			}
		}
	}
	for _, m := range a.snap.Machines {
		if m.State.Refreshed.IsZero() {
			continue
		}
		roster := savedRoster{At: m.State.Refreshed}
		for i := range m.State.Agents {
			ag := &m.State.Agents[i]
			if ag.Host != "" || ag.Window == "" {
				continue
			}
			id := Route{Machine: m.Name, Window: ag.Window}.paneID()
			if !keep[id] {
				continue
			}
			// Keep the group even when only an Inbox item made the agent wait.
			state := ag.State
			switch appui.GroupOf(*ag, itemOf(m.State.Items, *ag)) {
			case appui.GroupNeeds:
				if state != dc.AgentErrored {
					state = dc.AgentNeedsInput
				}
			case appui.GroupQuiet:
				if state == dc.AgentNeedsInput || state == dc.AgentErrored {
					state = dc.AgentIdle
				}
			}
			roster.Agents = append(roster.Agents, dc.Agent{
				Window: ag.Window, Session: ag.Session, Name: ag.Name, Harness: ag.Harness,
				Parent: ag.Parent, StartedBy: ag.StartedBy, LinkLead: ag.LinkLead,
				State: state, StateAt: ag.StateAt, FinishedUnread: ag.FinishedUnread, Settled: ag.Settled,
			})
		}
		if len(roster.Agents) > 0 {
			next[m.Name] = roster
		}
	}
	if len(next) == 0 && len(cache.saved) == 0 {
		return
	}
	cache.saved = next
	if data, err := json.Marshal(next); err == nil {
		_ = a.Hooks.Keep(keptWorkers, data)
	}
}
