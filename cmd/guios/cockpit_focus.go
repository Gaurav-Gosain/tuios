package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	tabThread      = "thread"
	tabChanges     = "changes"
	tabCheckpoints = "checkpoints"
	tabMail        = "mail"
	tabBoard       = "board"
)

var ckTabOrder = []string{tabThread, tabChanges, tabCheckpoints, tabMail, tabArtifacts}

func ckTabTitle(t string) string {
	switch t {
	case tabChanges:
		return locales.CockpitTabChanges()
	case tabCheckpoints:
		return locales.CockpitTabCheckpoints()
	case tabMail:
		return locales.CockpitTabMail()
	case tabBoard:
		return locales.CockpitTabBoard()
	case tabArtifacts:
		return locales.CockpitTabArtifacts()
	}
	return locales.CockpitTabThread()
}

func (a *App) ckStepTab(d int) {
	i := slices.Index(ckTabOrder, a.ck.tab)
	if i < 0 {
		i = 0
	}
	a.ckSetTab(ckTabOrder[(i+d+len(ckTabOrder))%len(ckTabOrder)])
}

func (a *App) ckSetTab(t string) {
	ck := &a.ck
	ck.tab = t
	ck.picked = t
	if ck.chosen == nil {
		ck.chosen = map[string]string{}
	}
	if ag, ok := a.ckSelectedAgent(); ok {
		ck.chosen[ag.Key()] = t
	}
	a.ckTabOpened()
}

func ckSourceShown(src string) bool {
	switch src {
	case "", "report", "stall", "detect", "activity", "hook", "recent":
		return false
	}
	return true
}

func (a *App) ckTabFor(r ckRow) string {
	ck := &a.ck
	it := r.item
	if it != nil && appui.NeedsItem(it) {
		if it.Kind == daemonclient.AttentionMail {
			a.ckSendAs(ck.rowAgent(r), true)
			return tabMail
		}
		return tabThread
	}
	ag := ck.rowAgent(r)
	if ag.State == "needs_input" || ag.State == "errored" {
		return tabThread
	}
	if t, ok := ck.chosen[ag.Key()]; ok && r.agent >= 0 && slices.Contains(ckTabOrder, t) {
		return t
	}
	if ck.picked != "" && slices.Contains(ckTabOrder, ck.picked) {
		return ck.picked
	}
	return tabThread
}

func (a *App) ckStatePill(pal *palette, ag client.Agent, it *daemonclient.AttentionItem) (string, ui.Color) {
	st, unread := a.ckShownStatus(ag, it)
	switch {
	case st == proto.Waiting:
		return locales.StatusNeedsYou(), pal.attnText
	case st == proto.Working:
		return locales.StatusWorking(), pal.work
	case st == proto.Failed:
		return locales.StatusFailed(), pal.dangerText
	case ckSilent(ag) && st == proto.Idle && !unread:
		return locales.StatusWorking(), pal.textMuted
	case unread:
		return locales.CockpitToReview(), pal.done
	case st == statusDone:
		return locales.StatusDone(), pal.textMuted
	}
	return locales.CockpitIdle(), pal.textMuted
}

func (a *App) cockpitFocus(c *ui.Context, pal *palette) {
	ck := &a.ck
	r, ok := a.ckSelected()
	if !ok || r.kind == ckRowHead || r.kind == ckRowMore {
		a.ckMessage(c, pal, locales.CockpitPickAgent(), locales.CockpitPickAgentDetail())
		return
	}
	ag := ck.rowAgent(r)
	if r.agent < 0 && r.item != nil {
		ag = client.Agent{Session: r.item.Session, Window: r.item.Window, Name: r.item.Name, Harness: r.item.Harness, Host: r.item.Host}
	}
	if ck.tab == "" {
		ck.tab = tabThread
	}
	pad := a.ckSide(24)
	if ck.stacked {
		pad = 14
	}
	ui.Column(c).Shrink(0).Padding(18, pad, 0, pad).Gap(4).Children(func() {
		var where []string
		where = append(where, ag.Session)
		if ag.Workspace > 0 {
			where = append(where, locales.CockpitWorkspace(ag.Workspace))
		}
		if ag.Cwd != "" {
			where = append(where, a.local().shortDir(ag.Cwd))
		}
		if ckSourceShown(ag.Source) {
			where = append(where, locales.CockpitStateFrom(ckSource(ag.Source)))
		}
		ui.Row(c).Gap(12).AlignItems(ui.Center).MinHeight(36).Children(func() {
			if ck.stacked {
				iconButton(c, "ck-back", chevronLeftIcon, a.tip(locales.CockpitBack(), ""), pal, func() { ck.stackFocus = false })
			}
			agentTile(c, pal, ag.Harness, 36, ui.Transparent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if l := a.ckAttemptLetter(ag); l != "" {
						attemptChip(c, pal, l)
					}
					name := oneLine(c, a.ckAgentName(ag), 16, wSemibold).TextColor(pal.text).Cursor(ui.CursorPointer)
					pointerTooltip(c, name, "ck-name", locales.CockpitOpenPane())
					if name.Clicked() && ag.Window != "" {
						a.goToAgent(ag)
					}
					if !ck.narrow && ag.Harness != "" {
						if m, ok := ag.Meta["model"].(string); ok && m != "" {
							oneLine(c, m, fsSmall, 0).TextColor(pal.textFaint).Shrink(2)
						}
					}
				})
				oneLine(c, strings.Join(where, " · "), fsSmall, 0).TextColor(pal.textFaint)
			})
			if !(r.item != nil && ckAnswerable(*r.item)) {
				word, col := a.ckStatePill(pal, ag, r.item)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(col).Shrink(0)
					ui.Text(c, word).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine()
				})
			}
			if a.ckHasSiblings(ag) && !ck.narrow {
				if sizedButton(c, "ck-compare", locales.CockpitCompare(), "", false, hControl, rControl, pal) {
					a.openCompare()
				}
			}
			switch {
			case ag.Window == "":
			case r.item != nil && a.ckCardOpensPane(*r.item):
			case ck.narrow:
				iconButton(c, "ck-open", openFileIcon, locales.CockpitOpenPane()+" (↵)", pal, func() { a.goToAgent(ag) })
			default:
				cap := "↵"
				if ck.cardShown || ck.reply.box.FocusWithin(c) {
					cap = ""
				}
				if sizedButton(c, "ck-open", locales.CockpitOpenPane(), cap, false, hControl, rControl, pal) {
					a.goToAgent(ag)
				}
			}
		})
		a.agentUsage(c, pal, ag)
		tabs := ui.Row(c)
		if ck.narrow {
			tabs = ui.ScrollHorizontal(c.Key("tabs")).Shrink(0).Padding(0, 0, 10, 0)
		}
		tabs.Gap(2).Margin(12, 0, 8, 0).FocusGroup(ui.Horizontal).Children(func() {
			for _, t := range ckTabOrder {
				a.ckTab(c, pal, t, ag)
			}
		})
	})
	ck.cardShown = r.item != nil && ckAnswerable(*r.item)
	ck.tabMin = ckTabMinH
	if ck.tab == tabChanges && ck.focusW > 0 && ck.focusW < 380 {
		ck.tabMin = 154
	}
	if r.item != nil && ckIsEdit(*r.item) {
		ck.tabMin = ckTabMinEdit
	}
	cardUnder := ck.cardShown && ck.tab == tabThread && a.ckThreadEmpty(ag)
	if ck.cardShown && (ck.tab == tabThread || ck.tab == tabMail) {
		if cardUnder {
			ck.tabMin = sp3
		} else if f := ck.focusRect; f.H > 0 && ck.replyBox.H > 0 {
			available := f.Y + f.H - ck.tabY - ck.replyBox.H - ckReplyMarginB
			ck.tabMin = min(ck.tabMin, max(sp3, available-ckCardKeepH))
		}
	}
	tabCol := ui.Column(c.Key("tab-" + ck.tab))
	replyFull := ck.reply.full && (ck.tab == tabThread || ck.tab == tabMail)
	switch {
	case replyFull:
		tabCol.Shrink(0).Height(ck.tabMin)
	case cardUnder:
		tabCol.Shrink(1).MinHeight(sp3)
	default:
		tabCol.Grow(1).MinHeight(ck.tabMin)
	}
	ck.tabH, ck.tabY = tabCol.Bounds().H, tabCol.Bounds().Y
	tabCol.ClipY().AlignItems(ui.Stretch).Children(func() {
		switch ck.tab {
		case tabChanges:
			a.changesView(c, pal, ag)
		case tabCheckpoints:
			a.checkpointsView(c, pal, ag)
		case tabMail:
			a.mailView(c, pal, ag)
		case tabArtifacts:
			a.artifactsView(c, pal, ag)
		default:
			a.threadView(c, pal, ag)
		}
	})
	card := r.item != nil && ckAnswerable(*r.item)
	if !card && ck.tab != tabThread && ck.tab != tabMail {
		return
	}
	if card {
		keep, cut := min(ck.cardH, ckCardKeepH), float32(0)
		compact := false
		if f := ck.focusRect; f.H > 0 && ck.tab == tabChanges {
			room := f.Y + f.H - ck.tabY - ck.tabMin
			compact = room < ckCardKeepH || ck.focusW > 0 && ck.focusW < 380
			keep = min(keep, room)
		} else if f.H > 0 && ck.replyBox.H > 0 {
			room := f.Y + f.H - ck.tabY - ck.tabMin - ck.replyBox.H - ckReplyMarginB
			compact = room <= ckCardKeepH || ckHeld(*r.item) && room < 320
			if ckHeld(*r.item) {
				keep = min(ck.cardH, room)
			}
			if room < keep {
				cut = min(ckCardCutGap, max(0, room-64))
				keep = room - cut
			}
		}
		if keep = max(64, keep); keep != ck.cardKeep {
			ck.cardKeep = keep
			c.AnimationFrame()
		}
		outer := ui.Scroll(c.Key("ck-card")).Shrink(1).MinHeight(keep).Margin(0, 0, cut, 0)
		ck.cardView = outer.Bounds()
		outer.Children(func() {
			inner := ui.Column(c.Key("ck-card-in")).AlignItems(ui.Stretch).Padding(0, 0, 28, 0)
			ck.cardH = inner.Bounds().H
			inner.Children(func() {
				a.approvalCard(c, pal, ag, *r.item, compact)
			})
		})
	}
	ck.gapH = 0
	if cardUnder && !replyFull {
		gap := ui.Box(c.Key("ck-card-gap")).Grow(1).MinHeight(0)
		ck.gapH = gap.Bounds().H
	}
	if ck.tab == tabThread || ck.tab == tabMail {
		a.replyBox(c, pal, ag)
	}
}

func (a *App) ckThreadEmpty(ag client.Agent) bool {
	th := a.ck.threads[threadKey(ag)]
	return th == nil || len(th.items) == 0 && !th.unsupported && !th.failed
}

const (
	ckTabMinH      = 120
	ckCardKeepH    = 220
	ckReplyMarginB = 12
	ckCardCutGap   = 10
	ckTabMinEdit   = 32
)

func (a *App) ckTab(c *ui.Context, pal *palette, t string, ag client.Agent) {
	on := a.ck.tab == t
	b := ui.ButtonBase(c.Key("tab-"+t)).Height(hControl).Padding(0, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Radius(rControl).Label(ckTabTitle(t))
	switch {
	case on:
		b.Background(pal.control)
	case b.Pressed():
		b.Background(pressedQuiet(pal))
	case b.Hovered():
		b.Background(pal.rowHover)
	}
	col := pal.textFaint
	if on || b.Hovered() {
		col = pal.text
	}
	b.Children(func() {
		ui.Text(c, ckTabTitle(t)).FontSize(fsBody).FontWeight(wMedium).TextColor(col).SingleLine()
		if t != tabArtifacts {
			return
		}
		if n, fresh := a.artifactCount(ag); n > 0 {
			ui.Text(c, itoa(n)).FontSize(fsSmall).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine()
			if fresh {
				ui.Box(c).Size(6, 6).Radius(3).Background(pal.attention).Shrink(0)
			}
		}
	})
	if b.Clicked() {
		c.Invalidate()
		a.ckSetTab(t)
		a.ck.fleetFocus.Focus()
	}
}

func ckHeld(it daemonclient.AttentionItem) bool {
	return (it.Kind == daemonclient.AttentionApproval || it.Kind == daemonclient.AttentionPlan) && it.RequestID != ""
}

func ckAnswerable(it daemonclient.AttentionItem) bool {
	switch it.Kind {
	case daemonclient.AttentionApproval, daemonclient.AttentionPlan, daemonclient.AttentionQuestion:
		return it.Host == ""
	}
	return false
}

func ckShownKey(it daemonclient.AttentionItem) string {
	return strings.Join([]string{it.ID, it.RequestID, it.Summary, strings.Join(it.Options, ","),
		strings.Join(it.AlwaysScope, "\n"), it.Kind, strings.Join(it.Risk, ","), it.PlanSHA, strconv.FormatBool(it.HeldEdit)}, "\x00")
}

type ckPeek struct {
	window, promptID, item string
	lines                  []string
	actions                []string
	risk                   []string
	loading, partial       bool
	at                     time.Time
}

func (a *App) approvalCard(c *ui.Context, pal *palette, ag client.Agent, it daemonclient.AttentionItem, compact bool) {
	ck := &a.ck
	now := c.Now()
	key := ckShownKey(it)
	ck.cardKey = key
	a.ckNoteHeld(it)
	if ck.shown.key != key {
		ck.shown = ckShown{key: key, since: now}
		ck.armed = ckArmed{}
	}
	fresh := now.Sub(ck.shown.since) < ckNewFlash
	if fresh {
		c.After(ckNewFlash - now.Sub(ck.shown.since))
	}
	held := ckHeld(it)
	if !held {
		a.ckFetchPeek(ag, it)
	}
	question := !held && (it.Kind == daemonclient.AttentionQuestion || it.Kind == daemonclient.AttentionAsk)
	openAbove := compact && (ck.focusW == 0 || ck.focusW >= 340) && ag.Window != "" && a.ckCardOpensPane(it)
	pk := ck.peek
	risky := len(it.Risk) > 0 || pk != nil && len(pk.risk) > 0
	card := ui.Column(c.Key("approval")).Shrink(0).Margin(1, a.ckSide(24), 12, a.ckSide(24)).Padding(20, 24).Gap(12).Radius(12)
	commandPad := float32(12)
	if compact {
		card.Padding(12, 24).Gap(6)
		commandPad = 6
	}
	raised(card.Background(pal.raised), pal)
	card.Children(func() {
		age := ago(it.Since/int64(time.Millisecond), now)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(pal.attention).Shrink(0)
			ui.Text(c, locales.StatusNeedsYou()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.attnText).SingleLine().Shrink(0)
			ui.Text(c, "· "+age).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Shrink(0)
			ui.Spacer(c)
			if openAbove && sizedButton(c, "ans-open", locales.CockpitOpenPane(), "↵", false, hControl, rControl, pal) {
				a.goToAgent(ag)
			}
			if risky {
				chip(c, pal, pal.danger.Alpha(roles.DangerTagTint), pal.dangerTag, func() {
					ui.Text(c, locales.CockpitRisky()).FontSize(fsSmall).FontWeight(wMedium).SingleLine()
				}).Shrink(0)
			}
		})
		verb, _ := ckLine2(ag, &it)
		title, sub, subTip := verb+"?", locales.CockpitWaits(ag.Name, age), ""
		switch tool, path, ok := ckAsk(it.Summary); {
		case question:
			title, sub = locales.CockpitNameAsks(ag.Name), ""
		case ok && (ckIsEdit(it) || ckEditTool(tool)):
			t, folder, size := a.ckEditTitle(it, tool, path, ag.Cwd)
			title, sub, subTip = t, strings.TrimSpace(folder+" "+size), path
		case ok:
			title = locales.PopAllowTool(tool)
		case it.Kind == daemonclient.AttentionApproval || it.Kind == daemonclient.AttentionPlan:
			title, sub = locales.CockpitWaits(ag.Name, age), ""
		}
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(fsDisplay).FontWeight(wSemibold).TextColor(pal.text).MaxLines(2)
			if sub != "" {
				s := oneLine(c, sub, fsBody, 0).TextColor(pal.textMuted)
				if subTip != "" {
					s.Tooltip(subTip)
				}
			}
		})
		tool, target, ok := ckAsk(it.Summary)
		if !ok {
			target = it.Summary
		}
		shell := transcriptview.ShellTool(tool)
		mono := a.termFamily()
		if ckIsEdit(it) {
			a.ckEditBlock(c, pal, it)
		} else if a.ckEndedEdit(c, pal, it) {
		} else if !held && pk != nil && pk.partial && shell {
			ui.Text(c, locales.CockpitAnswerInPane()).FontSize(fsBody).TextColor(pal.text)
		} else if !held && pk != nil && len(pk.lines) > 0 && (!question || len(pk.actions) > 0) {
			ui.ScrollHorizontal(c).Radius(rControl).Background(ckCodeBg(pal)).Padding(12, 16).Children(func() {
				text := strings.Join(pk.lines, "\n")
				var prompt ui.Element
				if shell {
					prompt = ui.RichText(c, a.commandRuns(c, pal, text, pal.text)...)
				} else {
					prompt = ui.Text(c, diffview.ExpandTabs(text, nil))
				}
				prompt.Font(mono).FontSize(fsCode).TextColor(pal.text).NoWrap()
			})
		} else if !held && shell && diffview.HasHeredoc(target) {
			ui.Text(c, locales.CockpitAnswerInPane()).FontSize(fsBody).TextColor(pal.text)
		} else if target != "" && question {
			ui.Text(c, target).FontSize(fsProse).LineHeight(22.0 / fsProse).TextColor(pal.text).MaxLines(6).Selectable()
		} else if target != "" && !ckEditTool(tool) {
			ui.Row(c).Radius(rControl).Background(ckCodeBg(pal)).Padding(commandPad, 16).Gap(8).Children(func() {
				ui.Text(c, "$").Font(mono).FontSize(fsCode).TextColor(pal.textFaint).Shrink(0)
				var command ui.Element
				if shell {
					command = ui.RichText(c, a.commandRuns(c, pal, target, pal.text)...)
				} else {
					command = ui.Text(c, target).MaxLines(6)
				}
				command.Font(mono).FontSize(fsCode).LineHeight(1.5).TextColor(pal.text).Grow(1).MinWidth(0).Selectable()
			})
		}
		rules := it.Risk
		if !held && pk != nil {
			rules = pk.risk
		}
		for _, name := range rules {
			why, ok := risk.Why(name)
			if !ok {
				why = locales.CockpitRiskYours()
			}
			if why != "" {
				why = strings.ToUpper(why[:1]) + why[1:]
			}
			ui.Text(c, locales.CockpitRiskLine(name, why)).FontSize(fsSmall).TextColor(pal.dangerText).MaxLines(2)
		}
		if ck.armed.decision != "" && ck.armed.item == key && now.Sub(ck.armed.at) <= ckRiskWindow {
			ui.Text(c, locales.CockpitClickAgain()).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.attnText)
			c.After(ck.armed.at.Add(ckRiskWindow).Sub(now))
		}
		reason := !question && slices.Contains(a.ckOptions(it, pk), "reason")
		if len(it.AlwaysScope) > 0 {
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.CockpitAlwaysAllows(strings.Join(it.AlwaysScope, ", "))).FontSize(fsSmall).TextColor(pal.textMuted).
					Grow(1).MinWidth(0).MaxLines(2)
				if reason && ghostButton(c, "ans-reason", ckDecisionWords("reason"), pal) {
					a.ckAnswer("reason")
					a.moveKeys("card")
				}
			})
		}
		reasonInRow := reason && len(it.AlwaysScope) == 0
		if ck.reasonFor == it.ID {
			in := textField(c, "reason", &ck.reason, locales.CockpitReasonPlaceholder(), 0, pal).AutoFocus()
			if in.Submitted() && strings.TrimSpace(ck.reason) != "" {
				a.ckSend(it, ag, "deny", ck.reason)
				ck.reasonFor, ck.reason = "", ""
				a.moveKeys("card")
			} else if in.Shortcut(0, ui.KeyEscape) {
				ck.reasonFor, ck.reason, ck.question = "", "", nil
				a.moveKeys("card")
			}
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			opts := a.ckOptions(it, pk)
			if question && (pk == nil || len(pk.actions) == 0) {
				opts = nil
				if sizedButton(c, "ans-reply", locales.CockpitReply(), "", false, hControl, rControl, pal) {
					a.ckFocusReply()
				}
				ui.Text(c, locales.CockpitAnswerByReply()).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(3).MinWidth(0).FillWidth()
			} else if len(opts) == 0 && pk != nil && pk.loading && !held {
				ui.Text(c, locales.CockpitReadingPrompt()).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(2).MinWidth(0).FillWidth()
				ui.Box(c).Size(0, hControl).Shrink(0)
			} else if len(opts) == 0 && (pk == nil || !pk.loading) {
				switch {
				case a.ckHoldEnded(it):
					ui.Text(c, locales.CockpitHoldEnded()).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(2).MinWidth(0).FillWidth()
				case !a.ckApprovalsOff(it, ag):
					ui.Text(c, locales.CockpitAnswerInPane()).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(2).MinWidth(0).FillWidth()
				}
				a.ckApprovalsOffLine(c, pal, it, ag)
				if !openAbove && ag.Window != "" && sizedButton(c, "ans-open", locales.CockpitOpenPane(), "↵", false, hControl, rControl, pal) {
					a.goToAgent(ag)
				}
			}
			asked := ""
			if q := ck.question; q != nil && q.item == key {
				asked = q.decision
			}
			deny := false
			for _, o := range ckButtonOrder(opts) {
				if o == "reason" {
					continue
				}
				if o == "deny" && asked == "" {
					deny = true
					continue
				}
				primary, keys := o == "once" && !risky, a.ckDecisionKey(o)
				fade := float32(1)
				switch {
				case asked == o:
					primary, keys = true, "↵"
				case asked != "":
					primary, fade = false, 0.55
				}
				ui.Row(c).Opacity(fade).Children(func() {
					words := ckDecisionWords(o)
					if o == "always" && ckSessionScope(it.AlwaysScope) {
						words = locales.CockpitAllowSession()
					}
					if capButton(c, "ans-"+o, words, keys, primary, pal) {
						a.ckAnswer(o)
						a.moveKeys("card")
					}
				})
			}
			if reasonInRow && ghostButton(c, "ans-reason", ckDecisionWords("reason"), pal) {
				a.ckAnswer("reason")
				a.moveKeys("card")
			}
			ui.Spacer(c)
			if !held && len(opts) > 0 {
				oneLine(c, locales.CockpitScreenPrompt(), fsSmall, 0).TextColor(pal.textFaint)
			}
			if deny && kindButton(c, "ans-deny", ckDecisionWords("deny"), a.ckDecisionKey("deny"), btnDanger, 32, rControl, pal, false) {
				a.ckAnswer("deny")
				a.moveKeys("card")
			}
		})
	})
}

func (a *App) ckOptions(it daemonclient.AttentionItem, pk *ckPeek) []string {
	if ckHeld(it) {
		var out []string
		_, editShown := a.ckEditAllowSHA(it)
		for _, o := range []string{"once", "always", "deny"} {
			if ckIsEdit(it) && o != "deny" && (o == "always" || !editShown) {
				continue
			}
			if slices.Contains(it.Options, o) {
				out = append(out, o)
			}
		}
		if it.DenyMessage && slices.Contains(it.Options, "deny") {
			out = append(out, "reason")
		}
		return out
	}
	if pk == nil {
		return []string{"once", "deny"}
	}
	var out []string
	for _, act := range pk.actions {
		switch act {
		case "approve":
			out = append(out, "once")
		case "approve_always":
			out = append(out, "always")
		case "deny":
			out = append(out, "deny")
		}
	}
	return out
}

func ckDecisionWords(d string) string {
	switch d {
	case "once":
		return locales.CockpitAllowOnce()
	case "always":
		return locales.CockpitAllowAlways()
	case "reason":
		return locales.CockpitRejectWhy()
	}
	return locales.CockpitReject()
}

func (a *App) ckDecisionKey(d string) string {
	switch d {
	case "once":
		if _, _, waiting := a.ckDraftWaiting(); waiting {
			return ""
		}
		return chordName(chAllow)
	case "always":
		return chordName(chAlways)
	case "deny":
		return chordName(chReject)
	}
	return ""
}

func (a *App) ckFetchPeek(ag client.Agent, it daemonclient.AttentionItem) {
	ck := &a.ck
	cl := a.cockpitClient()
	key := ckShownKey(it)
	if cl == nil || ck.peek != nil && ck.peek.window == ag.Window && ck.peek.item == key && (ck.peek.loading || ck.peek.at.After(time.Unix(0, it.Since))) {
		return
	}
	pk := &ckPeek{window: ag.Window, item: key, loading: true, at: time.Now()}
	ck.peek = pk
	go func() {
		var out struct {
			PromptID string   `json:"prompt_id"`
			Partial  bool     `json:"partial"`
			Lines    []string `json:"lines"`
			Options  []any    `json:"options"`
			Actions  []any    `json:"actions"`
			Risk     []string `json:"risk"`
		}
		err := cl.VerbInto("peek-prompt", map[string]any{"session": ag.Session, "window": ag.Window}, false, &out)
		a.update(func() {
			pk.loading = false
			if err != nil {
				return
			}
			pk.promptID, pk.lines, pk.risk, pk.partial = out.PromptID, out.Lines, out.Risk, out.Partial
			for _, x := range out.Actions {
				switch v := x.(type) {
				case string:
					pk.actions = append(pk.actions, v)
				case map[string]any:
					if s, ok := v["action"].(string); ok {
						pk.actions = append(pk.actions, s)
					}
				}
			}
		})
	}()
}

func (a *App) ckAnswer(decision string) bool {
	ck := &a.ck
	r, ok := a.ckSelected()
	if !ok || r.item == nil || !ckAnswerable(*r.item) {
		return false
	}
	it := *r.item
	ag := ck.rowAgent(r)
	if r.agent < 0 {
		ag = client.Agent{Session: it.Session, Window: it.Window, Name: it.Name}
	}
	now := time.Now()
	if ck.shown.key != ckShownKey(it) {
		return true
	}
	if decision == "reason" {
		a.ckOpenReason()
		return true
	}
	if !ckHeld(it) {
		pk := ck.peek
		switch {
		case pk == nil || pk.window != ag.Window || pk.loading:
			a.ckPromptToast(locales.CockpitReadingPrompt())
			return true
		case !slices.Contains(a.ckOptions(it, pk), decision):
			a.ckPromptToast(locales.CockpitAnswerInPane())
			return true
		}
	}
	rules := it.Risk
	if !ckHeld(it) && ck.peek != nil {
		rules = ck.peek.risk
	}
	if (decision == "once" || decision == "always") && len(rules) > 0 && !ck.confirmed {
		key := ckShownKey(it)
		armed := ck.armed.decision == decision && ck.armed.item == key && now.Sub(ck.armed.at) <= ckRiskWindow
		if !armed {
			ck.armed = ckArmed{decision: decision, item: key, at: now}
			return true
		}
		ck.armed = ckArmed{}
	}
	a.ckSend(it, ag, decision, "")
	return true
}

func (a *App) ckOpenReason() {
	r, ok := a.ckSelected()
	if !ok || r.item == nil || !ckHeld(*r.item) {
		return
	}
	if !r.item.DenyMessage {
		a.ckPromptToast(locales.CockpitNoReason())
		return
	}
	a.ck.reasonFor, a.ck.reason = r.item.ID, ""
}

func (a *App) ckSend(it daemonclient.AttentionItem, ag client.Agent, decision, message string) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	var verb string
	var p map[string]any
	allow := decision == "once" || decision == "always"
	if ckHeld(it) {
		verb = "reply-approval"
		p = map[string]any{"request_id": it.RequestID, "session": it.Session, "decision": decision, "summary": it.Summary}
		if message != "" {
			p["message"] = message
		}
		if allow && len(it.Risk) > 0 {
			p["risk_ack"] = it.Risk
		}
		if allow && it.Kind == daemonclient.AttentionPlan && it.PlanSHA != "" {
			p["plan_sha"] = it.PlanSHA
		}
		if allow && ckIsEdit(it) {
			sha, ok := a.ckEditAllowSHA(it)
			if !ok || decision != "once" {
				a.ckPromptToast(locales.CockpitAnswerInPane())
				return
			}
			p["edit_sha"] = sha
		}
	} else {
		verb = "respond"
		action := map[string]string{"once": "approve", "always": "approve_always", "deny": "deny"}[decision]
		p = map[string]any{"session": ag.Session, "window": ag.Window, "action": action, "timeout": 3000}
		if pk := a.ck.peek; pk != nil && pk.window == ag.Window {
			if pk.promptID != "" {
				p["prompt_id"] = pk.promptID
			}
			if allow && len(pk.risk) > 0 {
				p["risk_ack"] = pk.risk
			}
		}
	}
	name := ag.Name
	a.ckAnswered(it, ag)
	go func() {
		raw, err := cl.Verb(verb, p, true)
		a.update(func() {
			if err != nil {
				delete(a.ck.answered, it.ID)
				_, toast := ckAnswerOutcome(verb, name, decision, nil, err)
				a.toast(toast)
				a.ck.peek = nil
				a.refreshCockpit()
				return
			}
			taken, toast := ckAnswerOutcome(verb, name, decision, raw, nil)
			a.toast(toast)
			if taken {
				a.ckAdvanceAfter(ag)
			} else {
				delete(a.ck.answered, it.ID)
			}
			a.ck.peek = nil
			a.refreshCockpit()
		})
	}()
}

var _ = fmt.Sprint

func ckAnswerOutcome(verb, name, decision string, raw []byte, err error) (bool, string) {
	if err != nil {
		var ve *session.VerbCallError
		if verb == "reply-approval" && errors.As(err, &ve) && ve.Code == session.ErrVerbInvalidParams &&
			ve.Hint != nil && ve.Hint.Param == "request_id" {
			return false, locales.CockpitStoppedWaiting(name)
		}
		return false, ckAnswerError(err)
	}
	if verb == "reply-approval" {
		var out struct {
			Applied  bool   `json:"applied"`
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if jsonUnmarshal(raw, &out) != nil || !out.Applied || out.Decision == "" {
			if out.Reason == "changed" {
				return false, locales.CockpitCallChanged(name)
			}
			return false, locales.CockpitStoppedWaiting(name)
		}
		return true, locales.CockpitAnswered(name, ckDecisionWords(out.Decision))
	}
	var out struct {
		SettledBy string `json:"settled_by"`
	}
	if jsonUnmarshal(raw, &out) != nil {
		return false, locales.CockpitStillWaits(name)
	}
	switch out.SettledBy {
	case "state", "prompt":
		return true, locales.CockpitAnswered(name, ckDecisionWords(decision))
	case "gone":
		return false, locales.CockpitStoppedWaiting(name)
	}
	return false, locales.CockpitStillWaits(name)
}

func (a *App) ckCanReject() bool {
	r, ok := a.ckSelected()
	if !ok || r.item == nil {
		return false
	}
	it := *r.item
	if ckHeld(it) {
		return slices.Contains(it.Options, "deny")
	}
	if it.Kind != daemonclient.AttentionApproval && it.Kind != daemonclient.AttentionPlan {
		return false
	}
	pk := a.ck.peek
	return pk != nil && pk.window == it.Window && !pk.loading && slices.Contains(pk.actions, "deny")
}

func ckAnswerError(err error) string {
	var ve *session.VerbCallError
	if !errors.As(err, &ve) {
		return locales.CockpitAnswerFailed()
	}
	switch ve.Code {
	case "prompt_changed", "not_blocked", "no_prompt", "no_rule":
		return locales.CockpitAnswerInPane()
	case "not_human":
		return locales.CockpitNotHuman()
	case "risk_unacknowledged":
		return locales.CockpitJustChanged()
	}
	return locales.CockpitAnswerFailed()
}

func ckSource(src string) string {
	switch src {
	case "stall":
		return locales.CockpitSourceStall()
	case "screen":
		return locales.CockpitSourceScreen()
	case "osc":
		return locales.CockpitSourceOsc()
	case "detect":
		return locales.CockpitSourceDetect()
	case "transcript":
		return locales.CockpitSourceTranscript()
	case "program":
		return locales.CockpitSourceProgram()
	}
	return src
}

func ckButtonOrder(opts []string) []string {
	rank := map[string]int{"deny": 0, "once": 1, "always": 2, "reason": 3}
	out := slices.Clone(opts)
	slices.SortStableFunc(out, func(x, y string) int { return rank[x] - rank[y] })
	return out
}

func ckSessionScope(scope []string) bool {
	if len(scope) == 0 {
		return false
	}
	for _, l := range scope {
		if !strings.HasSuffix(l, " for this session") {
			return false
		}
	}
	return true
}

func capButton(c *ui.Context, key, label, keys string, primary bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(32).Padding(0, sp3, 0, sp3).Gap(sp2).Radius(rControl).AlignItems(ui.Center).Shrink(0).Label(label)
	if keys != "" {
		b.Tooltip(label + " (" + keys + ")")
	}
	bg, fg := pal.control, pal.text
	if primary {
		bg, fg = pal.primBg, pal.primFg
	}
	switch {
	case b.Pressed() && primary:
		bg = awayFrom(bg, fg, roles.PressStep)
	case b.Pressed():
		bg = pressedQuiet(pal).Over(bg)
	case b.Hovered() && primary:
		bg = awayFrom(bg, fg, roles.HoverStep)
	case b.Hovered():
		bg = pal.controlHover
	}
	face(b, pal, b.AnimateColor("bg", bg, ui.Animation{Duration: dPress})).TextColor(fg)
	b.Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).SingleLine()
		if keys != "" {
			ui.Text(c, keys).FontSize(fsCaption).FontWeight(wMedium).TextColor(hintOn(fg, bg)).SingleLine()
		}
	})
	return b.Clicked()
}

func ghostButton(c *ui.Context, key, label string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(hControlSm).Padding(0, sp2).Radius(rControl).AlignItems(ui.Center).Shrink(0).Label(label)
	fg, bg := pal.textMuted, ui.Transparent
	switch {
	case b.Pressed():
		bg, fg = pressedQuiet(pal), pal.text
	case b.Hovered():
		bg, fg = pal.rowHover, pal.text
	}
	b.Background(bg).TextColor(fg).Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).SingleLine()
	})
	return b.Clicked()
}

func (a *App) ckCardOpensPane(it daemonclient.AttentionItem) bool {
	if !ckAnswerable(it) || ckIsQuestion(it) {
		return false
	}
	pk := a.ck.peek
	return len(a.ckOptions(it, pk)) == 0 && (pk == nil || !pk.loading)
}

func (a *App) ckCardAllows(it daemonclient.AttentionItem) bool {
	return ckAnswerable(it) && !ckIsQuestion(it) && slices.Contains(a.ckOptions(it, a.ck.peek), "once")
}

func ckPromptKey(it daemonclient.AttentionItem) string {
	return it.Session + "\x00" + it.Window + "\x00" + it.Summary
}

func (a *App) ckNoteHeld(it daemonclient.AttentionItem) {
	if !ckHeld(it) {
		return
	}
	if a.ck.wasHeld == nil {
		a.ck.wasHeld = map[string]bool{}
	}
	a.ck.wasHeld[ckPromptKey(it)] = true
}

func (a *App) ckHoldEnded(it daemonclient.AttentionItem) bool {
	return !ckHeld(it) && a.ck.wasHeld[ckPromptKey(it)]
}
