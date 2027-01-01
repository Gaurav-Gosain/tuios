package appui

import (
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type listsRead struct {
	agents   []dc.Agent
	items    []dc.AttentionItem
	sessions []dc.SessionRow
	hosts    []dc.HostReport
	local    dc.HostReport
	run      string

	agentsErr, itemsErr, sessionsErr, hostsErr error
}

func (m *Model) readLists(agents, items, sessions, hosts bool) (got listsRead) {
	var reads []*dc.StateRead
	var done []func(error)
	add := func(verb string, params map[string]any, out any, failed *error, keep func()) {
		rd := &dc.StateRead{Verb: verb}
		if params != nil {
			rd.Params = params
		}
		reads = append(reads, rd)
		done = append(done, func(err error) {
			if err == nil {
				err = rd.Err
			}
			if err == nil {
				err = jsonx.Unmarshal(rd.Result, out)
			}
			if *failed = err; err == nil {
				keep()
			}
		})
	}
	if agents {
		var out struct {
			Agents []dc.Agent `json:"agents"`
		}
		add("list-agents", map[string]any{"all": true, "all_sessions": true}, &out, &got.agentsErr, func() { got.agents = out.Agents })
	}
	if items {
		var out struct {
			Items []dc.AttentionItem `json:"items"`
		}
		add("list-attention", map[string]any{"include_snoozed": true}, &out, &got.itemsErr, func() { got.items = out.Items })
	}
	if sessions {
		var out struct {
			Sessions []dc.SessionRow `json:"sessions"`
		}
		add("list-sessions", nil, &out, &got.sessionsErr, func() { got.sessions = out.Sessions })
	}
	if hosts {
		var out struct {
			Hosts []dc.HostReport `json:"hosts"`
			Load  dc.HostReport   `json:"load"`
		}
		add("list-hosts", nil, &out, &got.hostsErr, func() { got.hosts, got.local = out.Hosts, out.Load })
	}
	var err error
	got.run, err = m.r.ReadTogether(reads)
	for _, f := range done {
		f(err)
	}
	return got
}
