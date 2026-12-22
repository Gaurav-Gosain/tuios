package main

import (
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	ckFleetW      = 392
	ckFleetMinW   = 236
	ckStackBelow  = 680
	ckNarrowBelow = 440
	ckSideBelow   = 1400
	ckSideW       = 268
	ckRowH        = 58
	ckRowH1       = 30
)

func (a *App) ckIdleAllDone() bool {
	now := time.Now()
	n := 0
	for _, ag := range a.ck.agents {
		it := a.ckItemOf(ag)
		if ckShownGroup(ag, it, now) != ckIdle {
			continue
		}
		if st, _ := ckStatus(ag, it); st != statusDone {
			return false
		}
		n++
	}
	return n > 0
}

func ckGroupTitle(g int) string {
	switch g {
	case ckNeeds:
		return locales.CockpitGroupNeeds()
	case ckReview:
		return locales.CockpitGroupReview()
	case ckWorking:
		return locales.CockpitGroupWorking()
	case ckIdle:
		return locales.CockpitGroupIdle()
	case ckSettled:
		return locales.CockpitGroupSettled()
	}
	return locales.CockpitGroupSnoozed()
}

func harnessName(id string) string {
	switch id {
	case "claude-code":
		return "claude"
	case "gemini-cli":
		return "gemini"
	case "":
		return locales.CockpitNoHarness()
	}
	return id
}

func harnessIcon(id string) *ui.SVG {
	if i := programIcons[harnessName(id)]; i != nil {
		return i
	}
	return terminalIcon
}

func ckGround(pal *palette) ui.Color { return pal.well }

func ckPanel(e ui.Element, pal *palette) ui.Element {
	return paned(e.Background(pal.pane).Radius(rPane), pal).Clip()
}

func (a *App) cockpitCard(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	ck := &a.ck
	ck.rows = a.buildCockpitRows(c)
	ck.manyHarness = ck.harnessesShown() > 1
	a.ckTakeJump()
	a.ckClamp()
	a.ckTakeAdvance(c)
	cw := a.side.rowW
	ck.stacked = cw < ckStackBelow
	ck.narrow = cw < ckNarrowBelow
	ck.fleetW = ckFleetWidth(cw)
	if ck.stacked {
		ck.fleetW = cw - 2*cardGap
	}
	card := ui.Column(c.Key("cockpit")).Grow(1).MinHeight(0)
	ck.cardRect = card.Bounds()
	card.Children(func() {
		a.cockpitHeader(c, pal, bar, shown)
		empty := ck.loaded && len(ck.rows) == 0
		body := ui.Row(c.Key("ck-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Gap(paneGap)
		body.Children(func() {
			switch ck.view {
			case viewBoard:
				a.cockpitFleet(c, pal, 0, false)
				a.boardView(c, pal, "")
				return
			case viewMail:
				a.cockpitFleet(c, pal, 0, false)
				a.humanMailView(c, pal)
				return
			}
			if empty {
				a.cockpitFleet(c, pal, 0, true)
				return
			}
			if ck.stacked {
				focus := ck.stackFocus
				a.cockpitFleet(c, pal, 0, !focus)
				if focus {
					fc := ckPanel(ui.Column(c.Key("focus")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch), pal)
					ck.focusRect = fc.Bounds()
					ck.focusW = ck.focusRect.W
					fc.Children(func() {
						a.cockpitFocus(c, pal)
					})
				}
				return
			}
			a.cockpitFleet(c, pal, ckFleetWidth(cw), true)
			fc := ckPanel(ui.Column(c.Key("focus")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch), pal)
			ck.focusRect = fc.Bounds()
			ck.focusW = ck.focusRect.W
			fc.Children(func() {
				a.cockpitFocus(c, pal)
			})
			if cw > ckSideBelow {
				ckPanel(ui.Column(c.Key("ck-side")).Shrink(0).AlignItems(ui.Stretch), pal).Children(func() {
					a.cockpitSide(c, pal)
				})
			}
		})
		if a.ckFooterShown(c, empty) {
			a.cockpitHints(c, pal)
		}
		a.lightbox(c, pal)
	})
}

func (a *App) cockpitHeader(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	ck := &a.ck
	var n [ckGroups]int
	var head [ckGroups]bool
	for _, r := range ck.rows {
		if r.kind == ckRowHead {
			n[r.group] = r.count
			head[r.group] = true
		}
	}
	listShown := ck.view == viewAgents && !(ck.stacked && ck.stackFocus)
	if ck.loaded {
		n[ckNeeds] = len(ck.needs())
	}
	level := ck.head.level
	labels := !ck.stacked && level < ckHeadNoLabels
	iconNew := ck.narrow || level >= ckHeadIconNew
	counts := !ck.narrow && level < ckHeadNoCounts
	belowControls := ownControls && a.win != nil && controlsW() > 0 && a.side.rowW > 0 && a.side.rowW < 380
	if belowControls {
		ui.Box(c).Height(headerH - 8).Shrink(0).DragWindow()
	}
	hr := ui.Row(c.Key("ck-head")).Height(headerH).Shrink(0).AlignItems(ui.Center).Gap(sp3).Padding(0, ckHeadPadR, 0, a.chrome.headerPad).DragWindow()
	var title, mid, end ui.Rect
	hr.Children(func() {
		if shown < 0.5 {
			ui.Row(c).Absolute().Left(a.chrome.buttonsLeft(bar)).Top(0).Bottom(0).AlignItems(ui.Center).Gap(2).Opacity(1 - 2*shown).Children(func() {
				iconButton(c, "show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
			})
		}
		tr := ui.Row(c.Key("ck-head-title")).Gap(sp2).AlignItems(ui.Center).Shrink(0)
		title = tr.Bounds()
		tr.Children(func() {
			ui.Text(c, locales.CockpitTitle()).FontSize(fsTitle).FontWeight(wSemibold).TextColor(pal.text).SingleLine().Shrink(0)
		})
		count := func(key string, g int, st proto.Status, unread bool, label string) {
			if n[g] == 0 || !counts {
				return
			}
			if g == ckNeeds && head[g] && listShown && !ck.needsOnly {
				return
			}
			b := ui.ButtonBase(c.Key(key)).Height(hControlSm).Padding(0, 8).Gap(6).Radius(rRow).AlignItems(ui.Center).Shrink(0).Label(label)
			on := g == ckNeeds && ck.needsOnly
			switch {
			case on:
				b.Background(pal.attnSoft)
			case b.Hovered():
				b.Background(pal.rowHover)
			}
			b.Children(func() {
				ckMark(c, pal, st, unread, 12)
				ui.Text(c, itoa(n[g])).FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text).FontFeatures("tnum")
				if labels {
					ui.Text(c, label).FontSize(fsSmall).TextColor(pal.textMuted)
				}
			})
			if !labels {
				pointerTooltip(c, b, key+"-tip", label)
			}
			if b.Clicked() {
				c.Invalidate()
				if ck.view != viewAgents {
					a.ckSetView(viewAgents)
				} else if g == ckNeeds {
					ck.needsOnly = !ck.needsOnly
				} else if ck.folded[g] {
					a.ckToggleFold(g)
				}
			}
		}
		mr := ui.Row(c.Key("ck-head-mid")).Gap(sp3).AlignItems(ui.Center).Shrink(0)
		mid = mr.Bounds()
		mr.Children(func() {
			if ck.view != viewAgents {
				count("c-needs", ckNeeds, proto.Waiting, true, locales.CockpitCountNeeds())
				count("c-working", ckWorking, proto.Working, false, locales.CockpitCountWorking())
			}
			a.ckViewButton(c, pal, viewBoard, locales.CockpitTabBoard(), 0, locales.CockpitShowBoard())
			a.ckViewButton(c, pal, viewMail, locales.CockpitTabMail(), a.ck.mailNeeds(), locales.CockpitShowMail())
		})
		ui.Spacer(c)
		er := ui.Row(c.Key("ck-head-end")).Gap(sp3).AlignItems(ui.Center).Shrink(0)
		end = er.Bounds()
		er.Children(func() {
			if ck.err != "" {
				oneLine(c, ck.err, fsSmall, 0).TextColor(pal.dangerText).MaxWidth(320)
			}
			if iconNew {
				iconButton(c, "ck-new", plusIcon, a.tip(locales.CockpitNewAgent(), "agents.new"), pal, a.newAgent)
			} else if newAgentButton(c, pal, a.tip(locales.CockpitNewAgent(), "agents.new")) {
				a.newAgent()
			}
			iconButton(c, "ck-close", closeIcon, a.tip(locales.CockpitClose(), "agents.toggle"), pal, a.closeCockpit)
			if !belowControls {
				a.controlsRoom(c, 0)
			}
		})
	})
	room := a.side.rowW
	if room <= 0 {
		room = hr.Bounds().W
	}
	if room > 0 && title.W > 0 {
		need := a.chrome.headerPad + ckHeadPadR + title.W + mid.W + end.W + 3*sp3
		if ck.head.fit(level, need, room) {
			c.AnimationFrame()
		}
	}
}

const (
	ckHeadNoLabels = 1 + iota
	ckHeadIconNew
	ckHeadNoCounts
	ckHeadPadR = 10
)

type ckHeadFit struct {
	level int
	need  [ckHeadNoCounts + 1]float32
}

func (h *ckHeadFit) fit(level int, need, room float32) bool {
	h.need[level] = need
	next := level
	switch {
	case need > room && level < ckHeadNoCounts:
		next = level + 1
	default:
		for next > 0 && h.need[next-1] > 0 && h.need[next-1] <= room {
			next--
		}
	}
	h.level = next
	return next != level
}

func ckFleetWidth(w float32) float32 {
	return min(max(w-560, ckFleetMinW), ckFleetW)
}

func (a *App) cockpitFleet(c *ui.Context, pal *palette, width float32, shown bool) {
	ck := &a.ck
	col := ui.Column(c.Key("fleet")).AlignItems(ui.Stretch).
		Focusable().FocusRing(false).Bind(&ck.fleetFocus).Label(locales.CockpitTitle())
	if shown {
		ckPanel(col, pal)
	}
	if shown && width > 0 {
		ck.fleetRect = col.Bounds()
	} else {
		ck.fleetRect = ui.Rect{}
	}
	switch {
	case !shown:
		col.Width(0).Shrink(0)
	case width == 0:
		col.Grow(1).Basis(0).MinWidth(0)
	default:
		col.Width(width).Shrink(0)
	}
	a.cockpitKeys(c, col)
	if !shown {
		return
	}
	col.Children(func() {
		if !ck.loaded {
			ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
			return
		}
		if len(ck.rows) == 0 {
			a.cockpitEmpty(c, pal)
			return
		}
		a.ckBulkBar(c, pal)
		a.ckFilterBar(c, pal, width)
		ui.Scroll(c.Key("rows")).Grow(1).Padding(0, 8, 12, 8).Children(func() {
			for _, r := range ck.rows {
				switch r.kind {
				case ckRowHead:
					a.ckHead(c, pal, r)
				case ckRowMore:
					a.ckMore(c, pal, r)
				case ckRowBand:
					a.ckBandHead(c, pal, r)
				default:
					a.ckRowView(c, pal, r)
				}
			}
		})
	})
}

func (a *App) cockpitEmpty(c *ui.Context, pal *palette) {
	emptyBlock(c, pal, agentsIcon, locales.CockpitEmptyTitle(), locales.CockpitEmptyDetail(), false, func() {
		if button(c, "ck-empty-new", locales.CockpitNewAgent(), chordName(chNewAgent), true, pal) {
			a.newAgent()
		}
	})
}

func (a *App) ckHead(c *ui.Context, pal *palette, r ckRow) {
	ck := &a.ck
	row := ui.Row(c.Key(r.key)).Height(30).Padding(0, 10).Gap(8).AlignItems(ui.Center).Radius(rRow).Margin(6, 0, 0, 0).Cursor(ui.CursorPointer)
	if r.key == ck.sel {
		row.Background(pal.rowSelected)
	} else if row.Hovered() {
		row.Background(pal.rowHover)
	}
	if row.Clicked() {
		c.Invalidate()
		a.ckToggleFold(r.group)
	}
	row.Children(func() {
		if r.folded {
			ui.Icon(c, chevronIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
		} else if col, ok := ckGroupDot(pal, r.group); ok {
			ui.Box(c).Size(6, 6).Radius(3).Background(col).Shrink(0)
		}
		title := ckGroupTitle(r.group)
		if r.group == ckIdle && a.ckIdleAllDone() {
			title = locales.CockpitGroupDone()
		}
		oneLine(c, title, fsSmall, wMedium).TextColor(pal.textMuted)
		ui.Text(c, itoa(r.count)).FontSize(fsSmall).TextColor(pal.text4).FontFeatures("tnum").Shrink(0)
	})
}

func ckGroupDot(pal *palette, g int) (ui.Color, bool) {
	switch g {
	case ckNeeds:
		return pal.attention, true
	case ckWorking:
		return pal.work, true
	case ckReview:
		return pal.done, true
	}
	return ui.Color{}, false
}

func (a *App) ckFilterBar(c *ui.Context, pal *palette, width float32) {
	ck := &a.ck
	all := 0
	for _, n := range ck.groupN {
		all += n
	}
	pad, gap := float32(10), float32(6)
	if width > 0 && width < 290 {
		pad, gap = 4, 3
	}
	seg := func(key, label string, n int, on bool, count ui.Color, pick func()) {
		b := ui.ButtonBase(c.Key(key)).Height(26).Padding(0, pad).Gap(gap).Radius(6).AlignItems(ui.Center).Shrink(0).Label(label)
		switch {
		case on:
			b.Background(pal.control)
		case b.Hovered():
			b.Background(pal.rowHover)
		}
		col := pal.textFaint
		if on || b.Hovered() {
			col = pal.text
		}
		b.Children(func() {
			ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).TextColor(col).SingleLine()
			ui.Text(c, itoa(n)).FontSize(fsSmall).FontFeatures("tnum").TextColor(count).SingleLine()
		})
		if b.Clicked() {
			c.Invalidate()
			pick()
		}
	}
	ui.Row(c.Key("ck-filter")).Shrink(0).Padding(12, 12, 4, 12).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Wrap().MinWidth(0).Padding(3).Gap(2).Radius(rControl).Background(pal.chip).AlignItems(ui.Center).Children(func() {
			none := !ck.needsOnly && !ck.workingOnly && ck.kind == ""
			seg("ck-f-all", locales.CockpitFilterAll(), all, none, pal.textFaint, func() { ck.needsOnly, ck.workingOnly, ck.kind = false, false, "" })
			seg("ck-f-needs", locales.CockpitGroupNeeds(), ck.groupN[ckNeeds], ck.needsOnly, pal.attnText, func() { ck.needsOnly, ck.workingOnly, ck.kind = true, false, "" })
			seg("ck-f-working", locales.CockpitGroupWorking(), ck.groupN[ckWorking], ck.workingOnly, pal.textFaint, func() { ck.needsOnly, ck.workingOnly, ck.kind = false, true, "" })
		})
	})
}

func (a *App) ckMore(c *ui.Context, pal *palette, r ckRow) {
	row := ui.Row(c.Key(r.key)).Height(ckRowH1).Padding(0, 10, 0, 32).AlignItems(ui.Center).Radius(rRow).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(pal.rowHover)
	}
	if row.Clicked() {
		c.Invalidate()
		a.ckOpenMore(r.group)
	}
	row.Children(func() {
		ui.Text(c, locales.CockpitMore(r.count)).FontSize(fsSmall).TextColor(pal.textMuted)
	})
}

func ckLine2(ag client.Agent, it *daemonclient.AttentionItem) (verb, rest string) {
	if it != nil {
		s := it.Summary
		switch it.Kind {
		case daemonclient.AttentionApproval, daemonclient.AttentionPlan:
			if tool, target, ok := ckAsk(s); ok {
				return locales.CockpitAllowTool(tool), ckShortTarget(tool, target, ag.Cwd)
			}
			return locales.CockpitKindApproval(), s
		case daemonclient.AttentionQuestion, daemonclient.AttentionAsk:
			return locales.CockpitKindQuestion(), s
		case daemonclient.AttentionMail:
			return locales.CockpitMail(), s
		case daemonclient.AttentionErrored:
			return locales.CockpitFailed(), s
		}
		return "", s
	}
	if ag.Message != "" {
		if ckSilent(ag) && ag.StateAt > 0 {
			return "", locales.CockpitSilentMessage(ckSilentFor(ag, time.Now()), ag.Message)
		}
		if ckStopped(ag, it) {
			return "", locales.CockpitStopped(ag.Message)
		}
		return "", ag.Message
	}
	if ag.State == "working" {
		if now, _ := ag.Meta[session.AgentMetaNow].(string); now != "" {
			return ckNowWords(now, ag.Cwd)
		}
		if p, _ := ag.Meta[session.AgentMetaPrompt].(string); strings.TrimSpace(p) != "" {
			return "", strings.TrimSpace(p)
		}
	}
	return "", ""
}

func ckNowWords(now, cwd string) (verb, rest string) {
	tool, target, _ := strings.Cut(now, ": ")
	short := ckRelPath(target, cwd)
	switch {
	case ckCommand(tool):
		return locales.CockpitNowRunning(), target
	case slices.Contains(integration.EditTools, tool):
		return locales.CockpitNowEditing(), short
	case tool == "Read" || tool == "read_file" || tool == "view":
		return locales.CockpitNowReading(), short
	case tool == "Grep" || tool == "Glob" || tool == "search_file_content" || tool == "grep" || tool == "glob":
		return locales.CockpitNowSearching(), short
	case tool == "WebFetch" || tool == "WebSearch":
		return locales.CockpitNowFetching(), target
	}
	return tool, short
}

func ckShortTarget(tool, target, cwd string) string {
	if !slices.Contains(integration.EditTools, tool) || !filepath.IsAbs(target) {
		return target
	}
	if cwd = strings.TrimSuffix(cwd, "/"); cwd != "" && strings.HasPrefix(target, cwd+"/") {
		return strings.TrimPrefix(target, cwd+"/")
	}
	return proto.ShortDir(target)
}

func ckStopped(ag client.Agent, it *daemonclient.AttentionItem) bool {
	if it != nil || ag.Message == "" || ckSilent(ag) {
		return false
	}
	return ag.State == string(session.AgentStateIdle) || ag.State == string(session.AgentStateUnknown)
}

func (a *App) ckRowView(c *ui.Context, pal *palette, r ckRow) {
	ck := &a.ck
	ag := ck.rowAgent(r)
	name, harness := a.ckAgentName(ag), ag.Harness
	if r.item != nil && r.agent < 0 {
		name, harness = r.item.Name, r.item.Harness
	}
	if name == "" {
		name = locales.CockpitUnnamed()
	}
	verb, rest := ckLine2(ag, r.item)
	if ckSilent(ag) && r.item == nil {
		c.After(time.Second)
	}
	h := float32(ckRowH)
	sel := r.key == ck.sel
	row := ui.Row(c.Key(r.key)).Height(h).Padding(0, 12, 0, 10).Gap(12).AlignItems(ui.Center).Radius(rControl).Margin(0, 0, 2, 0)
	marked := a.ckMarked(r)
	bg := ui.Transparent
	switch {
	case sel:
		bg = pal.rowSelected
	case marked:
		bg = pal.accent.Alpha(0.10)
	case row.Hovered():
		bg = pal.rowHover
	}
	row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: dHoverOut}))
	if row.Clicked() && c.Modifiers() == ui.Cmd {
		a.ckFlipMark(r)
	} else if row.Pressed() || row.Clicked() {
		a.ckSelect(r)
		a.moveKeys("row")
	}
	if row.Clicked() && ck.stacked {
		ck.stackFocus = true
		c.Invalidate()
	}
	if row.DoubleClicked() && r.agent >= 0 {
		a.goToAgent(ag)
	}
	row.ContextMenu(func(m *ui.Menu) { a.ckRowMenu(m, r) })
	rowTooltip(c, row, "ck-tip-"+r.key, a.hostOf(ag.Session).shortDir(filepath.Clean(ag.Cwd)))
	st, unread := a.ckShownStatus(ag, r.item)
	since := ag.StateAt / int64(time.Millisecond)
	if r.item != nil && r.item.Since > 0 {
		since = r.item.Since / int64(time.Millisecond)
	}
	age := ago(since, c.Now())
	letter := a.ckAttemptLetter(ag)
	where := ag.Session
	if h := a.hostOf(ag.Session); h != nil && h.remote() {
		where += " · " + h.label()
	}
	room := ck.fleetW - 16 - 22 - 28 - 12 - natural(c, age, fsSmall, 0) - natural(c, name, fsBody, wMedium) - 16
	showWhere := where != "" && room >= natural(c, where, fsSmall, 0)
	row.Children(func() {
		if marked {
			ui.Row(c).Size(28, 28).Center().Shrink(0).Children(func() {
				ui.Icon(c, checkIcon).Size(16, 16).TextColor(pal.accentText).Label(locales.BulkMarkedRow())
			})
		} else {
			agentTile(c, pal, harness, 28, ckTileDot(pal, st, unread))
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if letter != "" {
					attemptChip(c, pal, letter)
				}
				oneLine(c, name, fsBody, wMedium).TextColor(pal.text)
				if showWhere {
					ui.Text(c, where).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Shrink(0)
				}
				ui.Spacer(c)
				ui.Text(c, age).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
			})
			if verb == "" && rest == "" && ag.Message == "" {
				rest = ck.spawnTasks[ag.Name]
			}
			if verb != "" || rest != "" {
				ui.RichText(c, ckLine2Spans(pal, verb, flat(rest), ckStopped(ag, r.item), st == proto.Failed)...).FontSize(fsSmall).SingleLine().Ellipsis("…").MinWidth(0)
			} else if ckSilent(ag) && ag.StateAt > 0 {
				ui.Text(c, locales.CockpitNoReportFor(ckSilentFor(ag, c.Now()))).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
			} else {
				ui.Text(c, locales.CockpitNoActivity()).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
			}
		})
	})
}

func ckTileDot(pal *palette, st proto.Status, unread bool) ui.Color {
	switch {
	case st == proto.Waiting:
		return pal.attention
	case st == proto.Failed:
		return pal.danger
	case unread:
		return pal.done
	}
	return ui.Transparent
}

func agentTile(c *ui.Context, pal *palette, harness string, size float32, dot ui.Color) ui.Element {
	bg, fg := pal.control, pal.textMuted
	switch harnessName(harness) {
	case "claude":
		bg, fg = ui.Hex("#d97757"), ui.Hex("#ffffff")
	case "codex":
		bg, fg = ui.Hex("#ffffff"), ui.Hex("#0c0c0e")
	case "gemini":
		bg, fg = ui.Hex("#1d2433"), ui.Hex("#8ab4f8")
	}
	t := ui.Box(c).Size(size, size).Shrink(0)
	t.Children(func() {
		ui.Row(c).Size(size, size).Radius(size * 0.27).Background(bg).Center().Children(func() {
			ui.Icon(c, harnessIcon(harness)).Size(size*0.62, size*0.62).TextColor(fg)
		})
		if dot.A > 0 {
			d := max(8, size*0.34)
			ui.Box(c).Absolute().Top(-2).Right(-2).Size(d, d).Radius(d/2).Background(dot).Border(2, pal.pane)
		}
	})
	return t
}

const attemptChipW = 16

func attemptChip(c *ui.Context, pal *palette, letter string) {
	ui.Row(c).Size(attemptChipW, attemptChipW).Shrink(0).Radius(rChip).Background(pal.accent.Alpha(0.16)).Center().
		Label(locales.CockpitAttempt(letter)).Children(func() {
		ui.Text(c, letter).FontSize(fsCaption).FontWeight(wSemibold).TextColor(pal.accentText).SingleLine()
	})
}

func ckLine2Spans(pal *palette, verb, rest string, stopped, failed bool) []ui.Span {
	col := pal.textMuted
	switch {
	case failed:
		col = pal.dangerText
	case stopped:
		col = pal.textFaint
	}
	var out []ui.Span
	if verb != "" {
		sep := ": "
		if rest == "" {
			sep = ""
		}
		out = append(out, ui.Span{Text: verb + sep, Color: col})
	}
	return append(out, ui.Span{Text: rest, Color: col})
}

func (a *App) ckRowMenu(m *ui.Menu, r ckRow) {
	ck := &a.ck
	if r.agent >= 0 {
		ag := ck.agents[r.agent]
		if m.Item(locales.CockpitOpenPane()).Chosen() {
			a.ckSelect(r)
			a.goToAgent(ag)
		}
		if m.Item(locales.CockpitReply()).Chosen() {
			a.ckSelect(r)
			a.ckFocusReply()
		}
		label := locales.CockpitSettle()
		if ag.Settled {
			label = locales.CockpitUnsettle()
		}
		if m.Item(label).Chosen() {
			a.ckSelect(r)
			a.ckSettle()
		}
	}
	if r.item != nil {
		m.Separator()
		if held := ckHeld(*r.item); held {
			if m.Item(locales.CockpitAllowOnce()).Chosen() {
				a.ckSelect(r)
				a.ckAskFor(askOnce)
			}
			if m.Item(locales.CockpitReject()).Chosen() {
				a.ckSelect(r)
				a.ckAnswer("deny")
			}
		}
		if r.item.HeldID != 0 && m.Item(locales.CockpitPassMail()).Chosen() {
			a.ckSelect(r)
			a.ckPassHeld(*r.item)
		}
		label := locales.CockpitSnooze()
		if r.item.SnoozedUntil != 0 {
			label = locales.CockpitWake()
		}
		if !ckHeld(*r.item) && m.Item(label).Chosen() {
			a.ckSelect(r)
			a.ckSnooze()
		}
		if m.Item(locales.CockpitDismiss()).Chosen() {
			a.ckSelect(r)
			a.ckDismiss()
		}
	}
}

func (a *App) cockpitKeys(c *ui.Context, col ui.Element) {
	ck := &a.ck
	key := func(mods ui.Modifiers, k ui.Key) bool { return col.Shortcut(mods, k) }
	if !ck.open {
		return
	}
	if ck.lightbox != nil {
		if key(0, ui.KeyEscape) {
			ck.lightbox = nil
			c.Invalidate()
		}
		return
	}
	if a.ownedKeys(col) {
		return
	}
	if a.keysHeld() && a.ownListKey(c, col) {
		c.Invalidate()
		return
	}
	if ck.question != nil && a.ckQuestionKeys(c, col) {
		return
	}
	if text, ok := typedText(col); ok {
		if !a.ckProse(text) {
			a.toast(locales.CockpitKeysNeedAgent())
		}
		c.Invalidate()
		return
	}
	if m, k, ok := listKeyIn(col); ok && a.listKey(m, k) {
		c.Invalidate()
		return
	}
	if a.ckChordKeys(col) {
		c.Invalidate()
	}
}

var listKeys = []struct {
	mods ui.Modifiers
	key  ui.Key
}{
	{0, ui.KeyTab}, {ui.Shift, ui.KeyTab}, {0, ui.KeyDown}, {0, ui.KeyUp},
	{0, ui.KeyPageDown}, {0, ui.KeyPageUp}, {0, ui.KeyHome}, {0, ui.KeyEnd},
	{0, ui.KeyEnter}, {0, ui.KeyLeft}, {0, ui.KeyRight}, {0, ui.KeyEscape},
}

func listKeyIn(col ui.Element) (ui.Modifiers, ui.Key, bool) {
	for _, k := range listKeys {
		if col.Shortcut(k.mods, k.key) {
			return k.mods, k.key, true
		}
	}
	return 0, 0, false
}

func (a *App) listKey(mods ui.Modifiers, k ui.Key) bool {
	ck := &a.ck
	is := func(m ui.Modifiers, x ui.Key) bool { return mods == m && k == x }
	if is(0, ui.KeyTab) {
		if ag, ok := a.ckSelectedAgent(); ok && ag.Window != "" && ag.Host == "" {
			a.ckFocusReply()
			return true
		}
	}
	switch {
	case is(0, ui.KeyDown), is(0, ui.KeyTab):
		a.ckMoveBy(1, 0)
	case is(0, ui.KeyUp), is(ui.Shift, ui.KeyTab):
		a.ckMoveBy(-1, 0)
	case is(0, ui.KeyPageDown):
		a.ckMoveBy(8, 0)
	case is(0, ui.KeyPageUp):
		a.ckMoveBy(-8, 0)
	case is(0, ui.KeyHome):
		a.ckMoveBy(0, -1)
	case is(0, ui.KeyEnd):
		a.ckMoveBy(0, 1)
	case is(0, ui.KeyEnter):
		if r, ok := a.ckSelected(); ok {
			switch {
			case r.kind == ckRowHead:
				a.ckToggleFold(r.group)
			case r.agent >= 0:
				a.goToAgent(ck.agents[r.agent])
			}
		}
	case ck.stacked && ck.stackFocus && (is(0, ui.KeyLeft) || is(0, ui.KeyEscape)):
		ck.stackFocus = false
	case ck.stacked && !ck.stackFocus && is(0, ui.KeyRight) && a.ckOnAgent():
		ck.stackFocus = true
	case is(0, ui.KeyRight), is(0, ui.KeyLeft):
		if r, ok := a.ckSelected(); ok && r.kind == ckRowHead {
			a.ckToggleFold(r.group)
		}
	case is(0, ui.KeyEscape):
		if ck.view != viewAgents {
			a.ckSetView(viewAgents)
		} else {
			a.closeCockpit()
		}
	default:
		return false
	}
	return true
}

func (a *App) ckMoveBy(d, to int) {
	ck := &a.ck
	switch to {
	case -1:
		for _, r := range ck.rows {
			if r.selectable() {
				a.ckSelect(r)
				return
			}
		}
	case 1:
		for _, r := range slices.Backward(ck.rows) {
			if r.selectable() {
				a.ckSelect(r)
				return
			}
		}
	}
	step := 1
	if d < 0 {
		step, d = -1, -d
	}
	for range d {
		a.ckMove(step)
	}
}

func (a *App) ckChordKeys(col ui.Element) bool {
	for _, ch := range ckChords {
		if ch.list && col.Shortcut(ch.mods, ch.key) {
			a.runChord(ch.id)
			return true
		}
	}
	return false
}

func (a *App) chordKey(mods ui.Modifiers, key ui.Key) bool {
	for _, ch := range ckChords {
		if ch.list && ch.mods == mods && ch.key == key {
			a.runChord(ch.id)
			return true
		}
	}
	return false
}

func (a *App) runChord(id chordID) {
	ck := &a.ck
	switch id {
	case chAllow:
		a.ckAllowChord()
	case chAlways:
		a.ckAskFor(askAlways)
	case chReject:
		if a.ckCanReject() {
			a.ckAnswer("deny")
		}
	case chSettle:
		a.ckSettle()
	case chUndoSettle:
		a.ckUndoSettle()
	case chSnooze:
		r, ok := a.ckSelected()
		switch {
		case ok && r.item != nil && !ckHeld(*r.item):
			a.ckSnooze()
		case ok && r.item != nil:
			a.toast(locales.CockpitNoSnoozeHeld())
		default:
			name := locales.CockpitUnnamed()
			if ag, ok := a.ckSelectedAgent(); ok && ag.Name != "" {
				name = ag.Name
			}
			a.toast(locales.CockpitNothingToSnooze(name))
		}
	case chBoard:
		if ck.view == viewBoard {
			a.ckSetView(viewAgents)
		} else {
			a.ckSetView(viewBoard)
		}
	case chMail:
		if ck.view == viewMail {
			a.ckSetView(viewAgents)
		} else {
			a.ckSetView(viewMail)
		}
	case chFilter:
		a.ckCycleFilter()
	case chGroup:
		a.ckStepGrouping()
	case chMark:
		a.ckToggleMark()
	case chMarkAll:
		a.ckMarkAll()
	case chTabPrev:
		a.ckStepTab(-1)
	case chTabNext:
		a.ckStepTab(1)
	}
}

func (a *App) ckFooterShown(c *ui.Context, empty bool) bool {
	ck := &a.ck
	switch {
	case ck.view != viewAgents:
		return true
	case empty:
		return false
	case c.Now().Sub(ck.nothingAt) < 1500*time.Millisecond, ck.question != nil:
		return true
	}
	return false
}

func (a *App) cockpitHints(c *ui.Context, pal *palette) {
	room := a.side.rowW - 28 - 100
	ui.Row(c).Height(hRow).Shrink(0).AlignItems(ui.Center).Gap(sp3).Padding(0, 14).Clip().Children(func() {
		hint := func(k, what string) {
			need := natural(c, k, fsCaption, wMedium) + 10 + 6 + natural(c, what, fsSmall, 0) + sp3
			if need > room {
				room = -1
				return
			}
			room -= need
			if k == "" {
				ui.Text(c, what).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine()
				return
			}
			keyHint(c, pal, k, what)
		}
		if d := c.Now().Sub(a.ck.nothingAt); d < 1500*time.Millisecond && a.ck.view == viewAgents {
			c.After(1500*time.Millisecond - d)
			msg := locales.CockpitNothingWaits()
			switch {
			case a.ck.nothingQuestion:
				msg = locales.CockpitQuestionTypeReply()
			case a.ck.nothingOff:
				msg = locales.CockpitApprovalsFirst()
			}
			ui.Text(c, msg).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).SingleLine()
			return
		}
		if a.ck.question != nil && a.ck.view == viewAgents {
			a.ckQuestionLine(c, pal)
			return
		}
		if b := a.ck.tabs.board; a.ck.view == viewBoard && b != nil && b.ask != "" {
			t, _ := b.card(b.ask)
			ag, _ := a.ckSelectedAgent()
			ui.Text(c, locales.CockpitAskGive(t.Title, ag.Name)).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			keyHint(c, pal, "↵", locales.CockpitGiveWord())
			keyHint(c, pal, "Esc", locales.CommonCancel())
			return
		}
		switch {
		case a.ck.view == viewBoard:
			hint("← →", locales.CockpitHintColumns())
			hint(chordName(chCardLeft)+" "+chordName(chCardRight), locales.CockpitHintMoveCard())
			hint(chordName(chClaim), locales.CockpitHintClaim())
			hint(chordName(chNewAgent), locales.CockpitHintNewAgent())
			hint("", locales.CockpitTypeToAddCard())
			hint("Esc", locales.CockpitHintList())
		case a.ck.view == viewMail && a.ck.reply.box.FocusWithin(c):
			hint("↵", locales.CockpitHintSend())
			hint("Esc", locales.CockpitHintBack())
		case a.ck.view == viewMail:
			hint("↑ ↓", locales.CockpitHintMove())
			hint("", locales.CockpitTypeToReply())
			hint("Esc", locales.CockpitHintList())
		case a.ck.reply.box.FocusWithin(c):
			hint("↵", locales.CockpitHintSend())
			hint("⇧↵", locales.CockpitHintNewLine())
			if ag, d, ok := a.ckDraftWaiting(); ok && d != nil && a.ckCardWaits(ag) {
				hint(keyName("CmdOrCtrl+Enter"), locales.CockpitHintQueue())
			} else if ok {
				hint(keyName("CmdOrCtrl+Enter"), locales.CockpitHintSendNow())
			}
			hint("Esc", locales.CockpitHintList())
		case a.ck.stacked && a.ck.stackFocus:
			hint("Esc", locales.CockpitHintBack())
			hint(chordName(chAllow), locales.CockpitHintAllow())
			hint("", locales.CockpitTypeToReply())
		case a.ck.stacked:
			hint("↵", locales.CockpitHintOpen())
			hint("→", locales.CockpitHintDetails())
		default:
			a.ckAllHints(hint)
		}
		ui.Spacer(c)
		if a.ck.narrow {
			return
		}
		n := 0
		for _, ag := range a.ck.agents {
			if ag.Window != "" {
				n++
			}
		}
		ui.Text(c, locales.CockpitAgentCount(n)).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
	})
}

func (a *App) ckAllHints(hint func(k, what string)) {
	r, ok := a.ckSelected()
	item := ok && r.item != nil
	question := item && ckIsQuestion(*r.item)
	answerable := item && ckAnswerable(*r.item) && !question
	allows := item && a.ckCardAllows(*r.item)
	if ag, _, waiting := a.ckDraftWaiting(); waiting && a.ckCardWaits(ag) {
		hint(chordName(chAllow), locales.CockpitHintQueue())
	} else if waiting {
		hint(chordName(chAllow), locales.CockpitHintSendNow())
	} else if allows {
		hint(chordName(chAllow), locales.CockpitHintAllow())
	}
	if answerable {
		if a.ckCanReject() {
			hint(chordName(chReject), locales.CockpitHintReject())
		}
	}
	if a.ckOnAgent() {
		hint("↵", locales.CockpitHintOpen())
		hint("", locales.CockpitTypeToReply())
	}
	if ag, ok := a.ckSelectedAgent(); ok && (ag.Settled || ag.State != "working") {
		hint(chordName(chSettle), locales.CockpitHintSettle())
	}
	if item && !ckHeld(*r.item) && !question {
		hint(chordName(chSnooze), locales.CockpitHintSnooze())
	}
	hint(chordName(chNewAgent), locales.CockpitHintNewAgent())
	hint(chordName(chFilter), locales.CockpitHintFilter())
	hint(chordName(chMark), locales.CockpitHintMark())
	if a.ckOnAgent() {
		hint(chordName(chTabPrev)+" "+chordName(chTabNext), locales.CockpitHintTabs())
	}
}

func (a *App) agentsRow(c *ui.Context, pal *palette) {
	waiting := a.needsCount()
	on := a.ck.open
	row := ui.Row(c.Key("agents-row")).Height(rowH).Padding(0, 10, 0, rowInset).Gap(10).AlignItems(ui.Center).Radius(rRow).
		Label(locales.ActionAgents()).Cursor(ui.CursorPointer)
	if pal.dark {
		row.Border(1, ui.Transparent)
	}
	switch {
	case on:
		chosen(row.Background(pal.rowSelected), pal)
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	pointerTooltip(c, row, "agents-tip", a.tip(locales.ActionAgents(), "agents.toggle"))
	if row.Clicked() && !a.ck.newHover {
		c.Invalidate()
		a.toggleCockpit()
	}
	row.Children(func() {
		ui.Box(c.Key("agents-icon")).Size(16, 16).Shrink(0).Children(func() {
			ui.Icon(c, tillyHeadIcon).Size(16, 16).TextColor(pal.textMuted)
			if waiting > 0 {
				ui.Box(c).Absolute().Top(-1).Right(-1).Size(6, 6).Radius(3).Background(pal.attention)
			}
		})
		oneLine(c, locales.ActionAgents(), fsBody, wMedium).TextColor(pal.text)
		ui.Spacer(c)
		if waiting > 0 {
			countBadge(c, waiting, pal.attnSoft, pal.attnText)
		}
		nb := ui.ButtonBase(c.Key("agents-new")).Size(22, 22).Radius(rRow).Center().Shrink(0).
			Label(locales.CockpitNewAgent()).Tooltip(a.tip(locales.CockpitNewAgent(), "agents.new"))
		if !row.Hovered() && !nb.Hovered() {
			nb.Opacity(0)
		} else if nb.Hovered() {
			nb.Background(pal.rowHover)
		}
		a.ck.newHover = nb.Hovered()
		nb.Children(func() { ui.Icon(c, plusIcon).Size(14, 14).TextColor(pal.textMuted) })
		if nb.Clicked() {
			c.Invalidate()
			a.newAgent()
		}
	})
}

func ckAsk(summary string) (tool, target string, ok bool) {
	v, rest, found := strings.Cut(summary, " ")
	if !found {
		return "", "", false
	}
	switch strings.ToLower(v) {
	case "allow", "approve":
	default:
		if t, ok := strings.CutSuffix(v, ":"); ok && ckToolName(t) {
			return t, rest, true
		}
		return "", "", false
	}
	if t, r, found := strings.Cut(rest, ": "); found && !strings.Contains(t, " ") {
		return t, r, true
	}
	if t, r, found := strings.Cut(rest, " "); found {
		return t, r, true
	}
	return strings.TrimSuffix(rest, "?"), "", true
}

func ckToolName(s string) bool {
	if s == "" || !unicode.IsLetter(rune(s[0])) {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' && r != '-' {
			return false
		}
	}
	return true
}

func (a *App) ckMessage(c *ui.Context, pal *palette, title, detail string) {
	emptyBlock(c, pal, nil, title, detail, false, nil)
}

func clock(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("15:04")
}

func ckCodeBg(pal *palette) ui.Color { return pal.well }

func ckMark(c *ui.Context, pal *palette, st proto.Status, unread bool, size float32) ui.Element {
	return statusIcon(c, pal, st, unread, size)
}

func (a *App) ckSide(min float32) float32 {
	return max(min, (a.ck.focusW-threadW)/2)
}

func newAgentButton(c *ui.Context, pal *palette, tip string) bool {
	b := ui.ButtonBase(c.Key("ck-new")).Height(hControlSm).Padding(0, 10, 0, 8).Gap(6).Radius(rControl).AlignItems(ui.Center).Shrink(0).
		Label(locales.CockpitNewAgent()).Tooltip(tip)
	fg := pal.textMuted
	switch {
	case b.Pressed():
		b.Background(pressedQuiet(pal))
		fg = pal.text
	case b.Hovered():
		b.Background(pal.rowHover)
		fg = pal.text
	}
	b.Children(func() {
		ui.Icon(c, plusIcon).Size(14, 14).TextColor(fg).Shrink(0)
		ui.Text(c, locales.CockpitNewAgent()).FontSize(fsBody).FontWeight(wMedium).TextColor(fg).SingleLine()
	})
	return b.Clicked()
}

func (a *App) ownListKey(c *ui.Context, col ui.Element) bool {
	if text, ok := typedText(col); ok {
		if !a.ckProse(text) {
			a.keepKey(heldKey{text: text, seq: c.ShortcutSeq()})
		}
		return true
	}
	if m, k, ok := listKeyIn(col); ok {
		a.keepKey(heldKey{mods: m, key: k, seq: c.ShortcutSeq()})
		return true
	}
	return false
}

func (ck *cockpit) agentHarnesses() int {
	var first string
	for _, ag := range ck.agents {
		switch {
		case ag.Harness == "" || ag.Harness == first:
		case first == "":
			first = ag.Harness
		default:
			return 2
		}
	}
	if first == "" {
		return 0
	}
	return 1
}

func (ck *cockpit) harnessesShown() int {
	seen := map[string]bool{}
	for _, r := range ck.rows {
		if r.kind == ckRowHead {
			continue
		}
		h := ck.rowAgent(r).Harness
		if r.item != nil && r.agent < 0 {
			h = r.item.Harness
		}
		if h != "" {
			seen[h] = true
		}
	}
	return len(seen)
}
