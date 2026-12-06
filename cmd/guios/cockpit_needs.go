package main

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type ckNeed = appui.Need

func (ck *cockpit) needs() []ckNeed { return appui.Needs(ck.agents, ck.items) }

func (a *App) needsCount() int {
	if a.ck.loaded {
		return len(a.ck.needs())
	}
	n := 0
	for _, s := range a.st.Sessions {
		if h := a.hostOf(s.ID); h.remote() {
			continue
		}
		for _, p := range s.Panes {
			if p.Status == proto.Waiting || p.Status == proto.Failed {
				n++
			}
		}
		for _, p := range s.Others {
			if p.Status == proto.Waiting || p.Status == proto.Failed {
				n++
			}
		}
	}
	return n
}

func (ck *cockpit) needAgents() map[int]bool {
	set := map[int]bool{}
	for _, n := range ck.needs() {
		if n.Agent >= 0 {
			set[n.Agent] = true
		}
	}
	return set
}

func (a *App) jumpToAttention() {
	ck := &a.ck
	if !ck.loaded {
		a.refreshCockpit()
		if a.jumpTo(func(s *proto.Session) bool { return s.Status == proto.Waiting }) {
			return
		}
		a.toast(locales.ToastNothingNeedsYou())
		return
	}
	needs := ck.needs()
	if len(needs) == 0 {
		if a.jumpTo(func(s *proto.Session) bool { return s.Unread }) {
			return
		}
		a.toast(locales.ToastNothingNeedsYou())
		return
	}
	cur := -1
	if ck.open {
		if r, ok := a.ckSelected(); ok {
			cur = slices.IndexFunc(needs, func(n ckNeed) bool {
				return r.agent >= 0 && n.Agent == r.agent || r.agent < 0 && n.Item != nil && r.item != nil && n.Item.ID == r.item.ID
			})
		}
	} else if s := a.session(a.selected); s != nil {
		pane := a.focusOf(s)
		cur = slices.IndexFunc(needs, func(n ckNeed) bool { return n.Agent >= 0 && ck.agents[n.Agent].Window == pane })
	}
	n := needs[(cur+1)%len(needs)]
	a.goToNeed(n)
}

func (a *App) goToNeed(n ckNeed) {
	ck := &a.ck
	inView := ck.open || n.Agent < 0 || n.Tier == appui.TierMail || n.Item != nil && ckHeld(*n.Item)
	if !inView {
		a.goToAgent(ck.agents[n.Agent])
		return
	}
	if !ck.open {
		a.toggleCockpit()
	}
	ck.view = viewAgents
	key := ""
	if n.Agent >= 0 {
		key = ck.agents[n.Agent].Key()
	}
	ck.jumpTo = &ckJump{agent: key}
	if n.Agent < 0 && n.Item != nil {
		ck.jumpTo.item = n.Item.ID
	}
}

type ckJump struct {
	agent, item, pane string
	then              func()
}

func (a *App) ckTakeJump() {
	ck := &a.ck
	j := ck.jumpTo
	if j == nil || j.pane != "" && !ck.loaded {
		return
	}
	ck.jumpTo = nil
	for _, r := range ck.rows {
		if r.kind == ckRowHead || r.kind == ckRowMore {
			continue
		}
		if j.item != "" && r.item != nil && r.item.ID == j.item || j.agent != "" && r.agent >= 0 && ck.agents[r.agent].Key() == j.agent ||
			j.pane != "" && r.agent >= 0 && ck.agents[r.agent].Host == "" && ck.agents[r.agent].Window == j.pane {
			a.ckSelect(r)
			ck.fleetFocus.Focus()
			if j.then != nil {
				j.then()
			}
			return
		}
	}
	if j.pane != "" {
		a.toast(locales.KeysNoAgentInPane())
	}
}

const (
	viewAgents = iota
	viewBoard
	viewMail
)
