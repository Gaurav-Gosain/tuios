package appui

import (
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TeamMember is an agent on a machine.
type TeamMember struct {
	Machine string
	Agent   dc.Agent
	Item    *dc.AttentionItem
	// Depth is 1 for an agent that the lead started, 2 for an agent that
	// one of those started, and so on.
	Depth int
}

// Team is a lead with the agents that it started, on every machine.
type Team struct {
	Lead    TeamMember
	Members []TeamMember
}

// Counts is how many members of the team are in each group.
func (t Team) Counts() (n [GroupQuiet + 1]int) {
	for _, m := range t.Members {
		n[GroupOf(m.Agent, m.Item)]++
	}
	return n
}

// TeamsOf finds the teams among the agents of the machines, in the order of
// names. An agent is in one team: that of the first lead of its chain. An
// agent whose lead is gone is in none.
func TeamsOf(names []string, state func(machine string) State) []Team {
	type id struct{ machine, window string }
	var order []id
	all := map[id]TeamMember{}
	lead := map[id]id{}
	for _, name := range names {
		st := state(name)
		for _, ag := range st.Agents {
			if ag.Host != "" || ag.Window == "" {
				continue
			}
			k := id{strings.ToLower(name), ag.Window}
			m := TeamMember{Machine: name, Agent: ag}
			for i := range st.Items {
				if it := &st.Items[i]; it.Host == "" && it.Window == ag.Window && it.Session == ag.Session && m.Item == nil {
					m.Item = it
				}
			}
			all[k] = m
			order = append(order, k)
			switch {
			case ag.LinkLead != nil:
				lead[k] = id{strings.ToLower(ag.LinkLead.Machine), ag.LinkLead.Window}
			case ag.Parent != nil && !ag.Parent.Gone:
				lead[k] = id{k.machine, ag.Parent.Window}
			case ag.Parent == nil && ag.StartedBy != nil:
				lead[k] = id{k.machine, ag.StartedBy.Window}
			}
		}
	}
	teams := map[id]*Team{}
	var roots []id
	for _, k := range order {
		root, depth := k, 0
		for depth < len(order) {
			up, ok := lead[root]
			if _, known := all[up]; !ok || !known || up == root {
				break
			}
			root, depth = up, depth+1
		}
		if depth == 0 || depth == len(order) {
			continue
		}
		if teams[root] == nil {
			teams[root] = &Team{Lead: all[root]}
			roots = append(roots, root)
		}
		m := all[k]
		m.Depth = depth
		teams[root].Members = append(teams[root].Members, m)
	}
	out := make([]Team, 0, len(roots))
	for _, r := range roots {
		out = append(out, *teams[r])
	}
	return out
}
