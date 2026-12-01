package main

import (
	"slices"
	"sort"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	needState = iota
	needMail
	needItem
)

type ckNeed struct {
	agent int
	item  *session.AttentionItem
	tier  int
	since int64
}

func needItemKind(it *session.AttentionItem) bool {
	return it.SnoozedUntil == 0 && it.Kind != session.AttentionFinished && it.Kind != session.AttentionOutbox
}

func (ck *cockpit) needs() []ckNeed {
	byKey := make(map[string]int, len(ck.agents))
	for i, ag := range ck.agents {
		if ag.Host == "" {
			byKey[ag.Session+"\x00"+ag.Window] = i
		}
	}
	at := map[int]int{}
	var out []ckNeed
	for i := range ck.agents {
		ag := ck.agents[i]
		if ag.State == "needs_input" || ag.State == "errored" {
			at[i] = len(out)
			out = append(out, ckNeed{agent: i, tier: needState, since: ag.StateAt})
		}
	}
	for i := range ck.items {
		it := &ck.items[i]
		if !needItemKind(it) {
			continue
		}
		tier := needItem
		switch it.Kind {
		case session.AttentionMail:
			tier = needMail
		case session.AttentionErrored:
			tier = needState
		}
		idx := -1
		if it.Window != "" && it.Host == "" {
			if j, ok := byKey[it.Session+"\x00"+it.Window]; ok {
				idx = j
			}
		}
		if idx < 0 {
			out = append(out, ckNeed{agent: -1, item: it, tier: tier, since: it.Since})
			continue
		}
		if k, ok := at[idx]; ok {
			n := &out[k]
			if n.item == nil {
				n.item = it
			}
			n.tier = min(n.tier, tier)
			if it.Since > 0 && (n.since == 0 || it.Since < n.since) {
				n.since = it.Since
			}
			continue
		}
		at[idx] = len(out)
		out = append(out, ckNeed{agent: idx, item: it, tier: tier, since: it.Since})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].tier != out[j].tier {
			return out[i].tier < out[j].tier
		}
		return out[i].since < out[j].since
	})
	return out
}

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
		if n.agent >= 0 {
			set[n.agent] = true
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
				return r.agent >= 0 && n.agent == r.agent || r.agent < 0 && n.item != nil && r.item != nil && n.item.ID == r.item.ID
			})
		}
	} else if s := a.session(a.selected); s != nil {
		pane := a.focusOf(s)
		cur = slices.IndexFunc(needs, func(n ckNeed) bool { return n.agent >= 0 && ck.agents[n.agent].Window == pane })
	}
	n := needs[(cur+1)%len(needs)]
	a.goToNeed(n)
}

func (a *App) goToNeed(n ckNeed) {
	ck := &a.ck
	inView := ck.open || n.agent < 0 || n.tier == needMail || n.item != nil && ckHeld(*n.item)
	if !inView {
		a.goToAgent(ck.agents[n.agent])
		return
	}
	if !ck.open {
		a.toggleCockpit()
	}
	ck.view = viewAgents
	key := ""
	if n.agent >= 0 {
		key = ck.agents[n.agent].Key()
	}
	ck.jumpTo = &ckJump{agent: key}
	if n.agent < 0 && n.item != nil {
		ck.jumpTo.item = n.item.ID
	}
}

type ckJump struct {
	agent, item string
}

func (a *App) ckTakeJump() {
	ck := &a.ck
	j := ck.jumpTo
	if j == nil {
		return
	}
	ck.jumpTo = nil
	for _, r := range ck.rows {
		if r.kind == ckRowHead || r.kind == ckRowMore {
			continue
		}
		if j.item != "" && r.item != nil && r.item.ID == j.item || j.agent != "" && r.agent >= 0 && ck.agents[r.agent].Key() == j.agent {
			a.ckSelect(r)
			ck.fleetFocus.Focus()
			return
		}
	}
}

const (
	viewAgents = iota
	viewBoard
	viewMail
)
