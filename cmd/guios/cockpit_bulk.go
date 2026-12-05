package main

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const ckBulkMax = 32

func (a *App) ckMarkKey(r ckRow) (string, bool) {
	if r.agent >= 0 && r.agent < len(a.ck.agents) {
		return a.ck.agents[r.agent].Key(), true
	}
	return "", false
}

func (a *App) ckMarked(r ckRow) bool {
	k, ok := a.ckMarkKey(r)
	return ok && a.ck.marks[k]
}

func (a *App) ckToggleMark() {
	if !a.ck.open {
		a.toggleCockpit()
		return
	}
	r, ok := a.ckSelected()
	if !ok {
		return
	}
	if a.ckFlipMark(r) {
		a.ckMove(1)
	}
}

func (a *App) ckFlipMark(r ckRow) bool {
	k, ok := a.ckMarkKey(r)
	if !ok {
		a.toast(locales.BulkOnlyAgents())
		return false
	}
	ck := &a.ck
	if ck.marks[k] {
		delete(ck.marks, k)
		return true
	}
	if ck.marks == nil {
		ck.marks = map[string]bool{}
	}
	ck.marks[k] = true
	return true
}

func (a *App) ckMarkAll() {
	if !a.ck.open {
		a.toggleCockpit()
		return
	}
	ck := &a.ck
	var keys []string
	for _, r := range ck.rows {
		if k, ok := a.ckMarkKey(r); ok && r.selectable() && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	all := len(keys) > 0
	for _, k := range keys {
		all = all && ck.marks[k]
	}
	if all {
		ck.marks = nil
		return
	}
	if ck.marks == nil {
		ck.marks = map[string]bool{}
	}
	for _, k := range keys {
		ck.marks[k] = true
	}
}

func (a *App) ckMarkedAgents() []client.Agent {
	ck := &a.ck
	var out []client.Agent
	seen := map[int]bool{}
	for _, r := range ck.rows {
		if r.agent >= 0 && !seen[r.agent] && ck.marks[ck.agents[r.agent].Key()] {
			seen[r.agent] = true
			out = append(out, ck.agents[r.agent])
		}
	}
	return out
}

func (a *App) ckMarkCount() int { return len(a.ckMarkedAgents()) }

func (a *App) ckClearMarks() { a.ck.marks = nil }

func (a *App) ckBulkLocal(skip func(client.Agent) bool) []client.Agent {
	var out []client.Agent
	var left []string
	for _, ag := range a.ckMarkedAgents() {
		who := a.ckAgentName(ag)
		switch {
		case ag.Host != "":
			left = append(left, locales.BulkOnHost(who, ag.Host))
		case skip != nil && skip(ag):
			left = append(left, locales.BulkWaitsOnPrompt(who))
		case len(out) == ckBulkMax:
			left = append(left, who)
		default:
			out = append(out, ag)
		}
	}
	if len(left) > 0 {
		a.toast(locales.BulkLeftOut(strings.Join(left, ", ")))
	}
	return out
}

func (a *App) ckBulkHeld() []daemonclient.AttentionItem {
	var out []daemonclient.AttentionItem
	for _, ag := range a.ckBulkLocal(nil) {
		for _, it := range a.ck.items {
			if it.Host == "" && it.Window == ag.Window && it.Session == ag.Session && ckHeld(it) {
				out = append(out, it)
			}
		}
	}
	return out
}

func (a *App) ckBulkReply() {
	targets := a.ckBulkLocal(func(ag client.Agent) bool { return ag.State == "needs_input" })
	if len(targets) == 0 {
		return
	}
	a.openPrompt(&promptState{
		open:        true,
		title:       locales.BulkReplyTitle(len(targets)),
		detail:      locales.BulkReplyDetail(),
		placeholder: locales.BulkReplyPlaceholder(),
		run: func(text string) {
			if strings.TrimSpace(text) == "" {
				return
			}
			for _, ag := range targets {
				a.sendReply(ag, &ckDraft{text: text}, false)
			}
			a.ckClearMarks()
		},
	})
}

func (a *App) ckBulkSettle() {
	cl := a.cockpitClient()
	targets := a.ckBulkLocal(nil)
	if cl == nil || len(targets) == 0 {
		return
	}
	a.ckClearMarks()
	go func() {
		n := 0
		var last error
		for _, ag := range targets {
			if ag.Settled {
				continue
			}
			if _, err := cl.Verb("mark-attention", map[string]any{"session": ag.Session, "window": ag.Window, "action": "settle"}, true); err != nil {
				last = err
				continue
			}
			n++
		}
		a.update(func() {
			if last != nil {
				a.toast(last.Error())
			}
			a.toast(locales.BulkSettled(n))
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckBulkDismiss() {
	cl := a.cockpitClient()
	targets := a.ckBulkLocal(nil)
	if cl == nil || len(targets) == 0 {
		return
	}
	var ids []string
	for _, ag := range targets {
		for _, it := range a.ck.items {
			if it.Host == "" && it.Window == ag.Window && it.Session == ag.Session && !ckHeld(it) {
				ids = append(ids, it.ID)
			}
		}
	}
	if len(ids) == 0 {
		a.toast(locales.BulkNothingToDismiss())
		return
	}
	a.ckClearMarks()
	go func() {
		var last error
		for _, id := range ids {
			if _, err := cl.Verb("dismiss-attention", map[string]any{"id": id}, true); err != nil {
				last = err
			}
		}
		a.update(func() {
			if last != nil {
				a.toast(last.Error())
			}
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckBulkDeny() {
	held := a.ckBulkHeld()
	if len(held) == 0 {
		a.toast(locales.BulkNoApproval())
		return
	}
	for _, it := range held {
		a.ckSend(it, a.ckAgentOf(it), "deny", "")
	}
	a.ckClearMarks()
}

func (a *App) ckBulkAllow() {
	var allow []daemonclient.AttentionItem
	var keys, held []string
	for _, it := range a.ckBulkHeld() {
		if it.Kind != session.AttentionApproval || len(it.Risk) > 0 || ckIsEdit(it) || !ckOffersOnce(it) {
			held = append(held, a.ckAgentName(a.ckAgentOf(it)))
			continue
		}
		allow = append(allow, it)
		keys = append(keys, ckShownKey(it))
	}
	if len(allow) == 0 && len(held) == 0 {
		a.toast(locales.BulkNoApproval())
		return
	}
	if len(allow) == 0 {
		a.toast(locales.BulkSecondLook(len(held), strings.Join(held, ", ")))
		return
	}
	var lines []string
	for _, it := range allow {
		lines = append(lines, a.ckAgentName(a.ckAgentOf(it))+": "+flat(it.Summary))
	}
	if len(held) > 0 {
		lines = append(lines, "", locales.BulkSecondLook(len(held), strings.Join(held, ", ")))
	}
	a.confirm = &confirmation{
		open:   true,
		title:  locales.BulkAllowTitle(len(allow)),
		detail: strings.Join(lines, "\n"),
		action: locales.BulkAllow(),
		run: func() {
			changed := 0
			for i, it := range allow {
				now, ok := a.ckItem(it.ID)
				if !ok || ckShownKey(now) != keys[i] {
					changed++
					continue
				}
				a.ckSend(now, a.ckAgentOf(now), "once", "")
				delete(a.ck.marks, a.ckAgentOf(now).Key())
			}
			if changed > 0 {
				a.toast(locales.BulkChanged(changed))
			}
		},
	}
}

func ckOffersOnce(it daemonclient.AttentionItem) bool {
	return len(it.Options) == 0 || slices.Contains(it.Options, session.ApprovalOnce)
}

func (a *App) ckItem(id string) (daemonclient.AttentionItem, bool) {
	for _, it := range a.ck.items {
		if it.ID == id {
			return it, true
		}
	}
	return daemonclient.AttentionItem{}, false
}

func (a *App) ckAgentOf(it daemonclient.AttentionItem) client.Agent {
	for _, ag := range a.ck.agents {
		if ag.Host == it.Host && ag.Session == it.Session && ag.Window == it.Window {
			return ag
		}
	}
	return client.Agent{Session: it.Session, Window: it.Window, Name: it.Name, Host: it.Host}
}

func (a *App) ckBulkBar(c *ui.Context, pal *palette) {
	n := a.ckMarkCount()
	if n == 0 {
		return
	}
	ui.Column(c.Key("bulk")).Shrink(0).Gap(2).Padding(6, 10).Background(pal.accent.Alpha(0.10)).Children(func() {
		ui.Row(c).Height(hControlSm).AlignItems(ui.Center).Gap(6).Children(func() {
			oneLine(c, locales.BulkMarked(n), fsSmall, wMedium).TextColor(pal.text)
			ui.Spacer(c)
			iconButton(c, "bulk-clear", closeIcon, locales.BulkClear(), pal, a.ckClearMarks)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(2).Wrap().Children(func() {
			if ghostButton(c, "bulk-reply", locales.BulkReply(), pal) {
				a.ckBulkReply()
			}
			if ghostButton(c, "bulk-allow", locales.BulkAllow(), pal) {
				a.ckBulkAllow()
			}
			if ghostButton(c, "bulk-deny", locales.BulkDeny(), pal) {
				a.ckBulkDeny()
			}
			if ghostButton(c, "bulk-settle", locales.BulkSettle(), pal) {
				a.ckBulkSettle()
			}
			if ghostButton(c, "bulk-dismiss", locales.BulkDismiss(), pal) {
				a.ckBulkDismiss()
			}
		})
	})
}
