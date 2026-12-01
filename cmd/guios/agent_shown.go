package main

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type ckPushed struct {
	state, reason, msg string
	at                 int64
}

func (a *App) followPanes() {
	ck := &a.ck
	pushed := map[string]ckPushed{}
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if a.hostOf(s.ID).remote() {
			continue
		}
		for _, list := range [][]proto.Pane{s.Panes, s.Others} {
			for _, p := range list {
				if p.AgentState != "" {
					pushed[p.ID] = ckPushed{p.AgentState, p.AgentReason, p.Message, p.AgentAt}
				}
			}
		}
	}
	ck.pushed, ck.pushedAt = pushed, time.Now()
	ck.layPushed()
}

func (ck *cockpit) layPushed() {
	for i := range ck.agents {
		ag := &ck.agents[i]
		if ag.Host != "" {
			continue
		}
		p, ok := ck.pushed[ag.Window]
		if !ok || p.at < ag.StateAt {
			continue
		}
		if p.state == "done" && ag.State != "done" {
			ag.FinishedUnread = true
		}
		ag.State, ag.Reason, ag.StateAt, ag.Message = p.state, p.reason, p.at, p.msg
	}
}

func (ck *cockpit) ckRefetched(began time.Time) {
	if ck.pushedAt.After(began) {
		ck.layPushed()
	}
}

func (a *App) shareAgentStates() {
	ck := &a.ck
	if !ck.loaded || len(ck.agents) == 0 {
		return
	}
	rows := make(map[string]*client.Agent, len(ck.agents))
	for i := range ck.agents {
		if ck.agents[i].Host == "" {
			rows[ck.agents[i].Window] = &ck.agents[i]
		}
	}
	take := func(p *proto.Pane) bool {
		ag := rows[p.ID]
		if ag == nil || p.Status == proto.Exited {
			return false
		}
		st, unread := a.ckShownStatus(*ag, a.ckItemOf(*ag))
		if st == statusDone {
			st = proto.Idle
		}
		if p.Status == st && p.Unread == unread {
			return false
		}
		p.Status, p.Unread = st, unread
		return true
	}
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if a.hostOf(s.ID).remote() {
			continue
		}
		changed := false
		for j := range s.Panes {
			changed = take(&s.Panes[j]) || changed
		}
		for j := range s.Others {
			changed = take(&s.Others[j]) || changed
		}
		if !changed {
			continue
		}
		if j := proto.Lead(s.Panes, s.Focus); j >= 0 {
			s.Pane, s.Lead = s.Panes[j], s.Panes[j].ID
		}
		for w := range s.Workspaces {
			ws := &s.Workspaces[w]
			st, unread, seen := proto.Idle, false, false
			for _, list := range [][]proto.Pane{s.Panes, s.Others} {
				for _, p := range list {
					n := p.Workspace
					if n == 0 {
						n = s.Workspace
					}
					if n != ws.N {
						continue
					}
					seen = true
					unread = unread || p.Unread
					if statusOrder(p.Status) > statusOrder(st) {
						st = p.Status
					}
				}
			}
			if seen {
				ws.Status, ws.Unread = st, unread
			}
		}
	}
}

func statusOrder(s proto.Status) int {
	switch s {
	case proto.Waiting:
		return 4
	case proto.Failed:
		return 3
	case proto.Working:
		return 2
	case proto.Idle:
		return 1
	}
	return 0
}
