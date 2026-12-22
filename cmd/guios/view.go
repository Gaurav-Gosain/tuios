package main

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	barMid   = 30
	topBar   = 2 * barMid
	headerH  = 2 * (barMid - cardGap)
	cardGap  = 8
	rowH     = hRow
	rowH2    = hRow2
	rowH3    = 64
	rowInset = 12
)

type chrome struct {
	shown     float32
	sideW     float32
	mainPad   float32
	headerPad float32
}

func (ch chrome) buttonsLeft(bar ui.TitleBar) float32 {
	return lead(bar) - (ch.sideW + ch.mainPad)
}

func lead(bar ui.TitleBar) float32 {
	if ownControls {
		return bar.Left + 2*cardGap
	}
	return bar.Left + cardGap
}

type sideSlide struct {
	from, cur, to float32
	start         time.Time
	set           bool
}

const sideLead = 8 * time.Millisecond

func (s *sideSlide) step(c *ui.Context, target, w float32) float32 {
	now := c.Now()
	switch {
	case !s.set:
		s.cur, s.to, s.set = target, target, true
	case target != s.to:
		s.from, s.to, s.start = s.cur, target, now.Add(-sideLead)
	}
	if s.cur == s.to {
		return s.cur
	}
	k := float32(now.Sub(s.start)) / float32(sidebarMotion.Duration)
	if k >= 1 || c.Instant() || c.Preferences().ReduceMotion {
		s.cur = s.to
		return s.cur
	}
	s.cur = s.from + (s.to-s.from)*sidebarMotion.Ease(max(k, 0))
	if d := s.to - s.cur; d*w < 0.5 && d*w > -0.5 {
		s.cur = s.to
		return s.cur
	}
	c.AnimationFrame()
	return s.cur
}

var sidebarMotion = ui.Animation{Duration: motionLayout.Duration, Ease: ui.CubicBezier(0.25, 1, 0.5, 1)}

func chromeFor(progress, width float32, bar ui.TitleBar) chrome {
	round := func(v float32) float32 { return float32(math.Round(float64(v))) }
	w := round(width * min(max(progress, 0), 1))
	s := w / width
	pad := round(cardGap * (1 - s))
	hidden, shown := lead(bar)+16+60, width+16
	x := round(hidden + (shown-hidden)*s)
	return chrome{shown: s, sideW: w, mainPad: pad, headerPad: x - w - pad}
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func (a *App) view(c *ui.Context) {
	a.seenDark = c.Theme().Dark
	a.sbLabels = a.sessionLabels()
	dialogInput = a.seeInput
	if a.dbg.on {
		t0 := time.Now()
		defer func() { a.debugFrame(time.Since(t0)) }()
	}
	if a.calm {
		c.DisableAnimations()
	}
	agoDue = time.Time{}
	if auditFrame != nil {
		defer auditFrame(a, c)
	}
	a.syncUsage()
	a.shareAgentStates()
	a.keyOwnerView(c)
	defer func() {
		if !agoDue.IsZero() {
			due := agoDue
			if t := due.Truncate(time.Minute); !t.Equal(due) {
				due = t.Add(time.Minute)
			}
			c.After(due.Sub(c.Now()))
		}
	}()
	a.looks()
	pal := paletteFor(c)
	if a.lastPal != nil && a.lastPal != pal {
		c.DisableAnimations()
	}
	a.lastPal = pal
	c.SetTheme(borderless(c, pal))

	a.ck.cardKey = ""
	if a.pendingToast != "" {
		showToast(c, a.pendingToast)
		a.pendingToast = ""
	}
	a.shortcuts(c)
	a.keysShortcut(c)

	bar := c.TitleBar()
	row := ui.Row(c).Fill().AlignItems(ui.Stretch)
	backdrop(c, row)
	winW0, winH0 := c.Size()
	a.winGrew = [2]float32{}
	if ws := [2]float32{winW0, winH0}; ws != a.winSeen {
		if a.winSeen[0] > 0 {
			a.winGrew = [2]float32{ws[0] - a.winSeen[0], ws[1] - a.winSeen[1]}
		}
		a.winSeen = ws
		c.AnimationFrame()
	}
	// Keep a readable terminal between the panels, including at larger font sizes.
	cw, _ := a.fontCell(a.set.FontSize*c.Zoom(), a.displayScale())
	minWork := 20*cw + 2*cardGap + 24
	// Limit only the rendered widths. A saved wide sidebar must leave room
	// for the workspace controls and a usable preview when the window shrinks.
	limit := max(minSidebar, winW0-defaultSidebar-2*cardGap)
	sidebarW := min(a.prefs.SidebarWidth, limit)
	rightW := min(a.rightWidth(), limit)
	tight := winW0 > 0 && winW0-sidebarW-rightW < max(minWork, minSidebar+2*cardGap)
	a.leftCrowded = winW0 > 0 && (winW0 < narrowWindow || a.panesCrowded || tight)
	if tight && a.leftForced && a.side.forced && !a.ck.open {
		// The most recently opened sidebar takes the other one's place.
		if a.sidebarSlide.to == 0 {
			a.side.forced = false
		} else {
			a.leftForced = false
		}
	}
	a.crowdedLast, a.panesCrowded = a.panesCrowded, false
	if !a.leftCrowded {
		a.leftForced = false
	}
	progress := a.sidebarSlide.step(c, b2f(a.sidebarShown()), sidebarW)
	a.chrome = chromeFor(progress, sidebarW, bar)
	shown := a.chrome.shown
	work := a.workSession()
	winW := winW0
	leftW := float32(0)
	if a.sidebarShown() {
		leftW = sidebarW
	}
	a.side.crowded = winW > 0 && (winW-leftW-rightW < max(minCards, minWork) || a.crowdedLast)
	if !a.side.crowded {
		a.side.forced = false
	}
	right := float32(0)
	p := row.AnimateTo("right", b2f(a.rightShown() && !a.ck.open), sidebarMotion)
	if work != nil {
		right = float32(math.Round(float64(rightW * min(max(p, 0), 1))))
	}
	if moving := func(v float32) bool { return v > 0 && v < 1 }; moving(progress) || moving(p) {
		holdLeases(80 * time.Millisecond)
		a.side.sliding = true
	} else if a.side.sliding {
		a.side.sliding = false
		releaseLeases()
	}
	a.side.barW = right
	rightPad := float32(math.Round(float64(cardGap * (1 - right/rightW))))
	a.side.edge = rightPad
	a.side.rowW = winW - a.chrome.sideW - right - a.chrome.mainPad - rightPad
	// Clip the terminal behind an oversized sidebar instead of shrinking its PTY.
	a.side.coverWidth = 0
	if (a.side.rowW < minWork && (right > 0 || a.chrome.sideW > 0)) ||
		(right > 0 && rightW < a.rightWidth()) ||
		(a.chrome.sideW > 0 && sidebarW < a.prefs.SidebarWidth) {
		a.side.coverWidth = winW - 2*cardGap
	}
	a.side.cf = nil
	a.side.files.showed, a.side.files.shown = a.side.files.shown, false
	row.Children(func() {
		w := a.chrome.sideW
		side := ui.Row(c).Width(w).Shrink(0).AlignItems(ui.Stretch).ClipX()
		if h := a.local(); h.conn == connReady && h.cl != nil && a.sidebarShown() && !a.pal.open && !a.picker.open && (a.confirm == nil || !a.confirm.open) {
			if files := side.DroppedFiles(); len(files) > 0 {
				go a.openProjectDirs(h, h.cl, slices.Clone(files), true)
			}
			if side.FileDragOver() {
				side.Background(pal.accent.Alpha(0.08)).Draw(func(p *ui.Painter, r ui.Rect) {
					p.Stroke(ui.Rect{X: r.X + 4, Y: r.Y + 4, W: r.W - 8, H: r.H - 8}, pal.accent.Alpha(0.55), 8, 1)
				})
			}
		}
		side.Children(func() {
			ui.Column(c).Width(sidebarW).Shrink(0).Margin(0, 0, 0, w-sidebarW).
				Opacity(0.4 + 0.6*shown).Children(func() { a.sidebar(c, pal, bar) })
		})
		main := ui.Column(c).Grow(1).MinWidth(0).Padding(cardGap, rightPad, cardGap, a.chrome.mainPad).DragWindow()
		main.Children(func() {
			if shown > 0.01 {
				a.resizeHandle(c, pal)
			}
			a.card(c, pal, bar, shown)
		})
		if right > 0 && work != nil {
			ui.Row(c.Key("right")).Width(right).Shrink(0).AlignItems(ui.Stretch).ClipX().Children(func() {
				ui.Column(c).Width(rightW).Shrink(0).AlignItems(ui.Stretch).Opacity(0.4 + 0.6*right/rightW).
					Children(func() { a.rightSidebar(c, pal, work, rightW) })
			})
			a.rightHandle(c, right)
		}
	})
	row.ObserveInput(a.seeInput)
	a.keepKeyboard(row)
	a.mainControls(c, pal, rightPad)
	keepOverlay(c)
	a.dropStalePromptToasts(c)
	toastsAt(c, a.toastBox())
	a.spawnView(c, pal)
	a.compareView(c, pal)
	a.paletteView(c, pal)
	a.navigatorView(c, pal)
	a.gotoView(c, pal)
	a.forwardsView(c, pal)
	a.warmPalette(c)
	a.helpView(c, pal)
	a.transfersView(c, pal)
	a.sidebarKeysView(c)
	a.debugView(c, pal)
	a.scrollbackView(c, pal)
	a.promptView(c, pal)
	a.pickerView(c, pal)
	a.confirmView(c, pal)
	a.pluginDialogView(c, pal)
	a.worktreeView(c, pal)
	a.keysCard(c, pal)
	a.keycastView(c, pal)
	a.celebrationView(c, pal)
	a.saverView(c, pal)
	a.keySink(c)
	if !a.previewShown {
		a.previewKey = ""
	}
	a.previewShown = false
	if !a.peek.shown {
		a.closePeek()
		a.peek = peek{}
	}
	a.peek.shown = false
	a.backupEdits(c)
	if later := a.later; len(later) > 0 {
		a.later = nil
		for _, fn := range later {
			fn()
		}
		c.Invalidate()
	}
}

func (a *App) resizeHandle(c *ui.Context, pal *palette) {
	h := ui.Box(c.Key("resize")).Absolute().Left(-4).Top(0).Bottom(0).Width(9).Cursor(ui.CursorResizeColumn).KeepFocus()
	if dx, _, ok := h.Dragged(); ok {
		if a.sideDrag == 0 {
			a.sideDrag = a.prefs.SidebarWidth
		}
		a.sideDrag += dx
		a.prefs.SidebarWidth = min(max(a.sideDrag, minSidebar), maxSidebar)
	} else if a.sideDrag != 0 && !h.Pressed() {
		a.sideDrag = 0
		a.savePrefs()
	}
	if h.DoubleClicked() {
		a.prefs.SidebarWidth = defaultSidebar
		a.savePrefs()
	}
}

func iconButton(c *ui.Context, key string, svg *ui.SVG, label string, pal *palette, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Size(hControl, 26).Radius(rRow).Center().TextColor(pal.textMuted).Label(label).Tooltip(label)
	if b.Pressed() {
		b.Background(pal.rowHover.Alpha(0.12))
	} else if b.Hovered() {
		b.Background(pal.rowHover)
		b.TextColor(pal.text)
	}
	b.Children(func() { ui.Icon(c, svg).Size(16, 16) })
	if b.Clicked() {
		fn()
	}
}

var tipsAt = map[string]ui.Point{}

func pointerTooltip(c *ui.Context, el ui.Element, key, s string) {
	el.Description(s)
	const below = 18
	px, py, over := el.PointerPosition()
	at, showing := tipsAt[key]
	if !showing {
		b := el.Bounds()
		at = ui.Point{X: b.X + px, Y: b.Y + py + below}
	}
	var spot ui.Element
	if over {
		ui.Overlay(c, func() {
			spot = ui.Box(c.Key(key+"-at")).Absolute().Left(at.X).Top(at.Y).Size(0, 0).PassThrough()
		})
	}
	shown := false
	ui.TooltipBase(c, el, func(tip ui.Element) {
		shown = true
		th := c.Theme()
		fill, text := th.Inverse, th.InverseText
		if fill == ui.Transparent {
			fill = th.Text
		}
		if text == ui.Transparent {
			text = th.Background
		}
		tip.MaxWidth(th.Space(80)).Padding(th.Space(1.25), th.Space(2)).Radius(th.Space(1.25)).
			Background(fill).TextColor(text).FontSize(th.FontSize - 1)
		raised(tip, paletteFor(c))
		tip.Children(func() { ui.Text(c, s) })
		if over {
			tip.AttachTo(spot, ui.AnchorTopLeft, ui.AnchorTopLeft)
		}
	})
	if shown {
		tipsAt[key] = at
	} else {
		delete(tipsAt, key)
	}
}

func renameInput(in ui.Element, pal *palette) ui.Element {
	return in.Height(hControlSm).Padding(0, 6).Radius(rRow).Background(pal.control).TextColor(pal.text).Border(2, pal.accent).FocusRing(false)
}

func rowTooltip(c *ui.Context, el ui.Element, key, s string) {
	el.Description(s)
	ui.TooltipBase(c, el, func(tip ui.Element) {
		th := c.Theme()
		fill, text := th.Inverse, th.InverseText
		if fill == ui.Transparent {
			fill = th.Text
		}
		if text == ui.Transparent {
			text = th.Background
		}
		size := th.FontSize - 1
		tip.Padding(th.Space(1.25), th.Space(2)).Radius(th.Space(1.25)).Margin(0, 0, 0, sp2).
			Background(fill).TextColor(text).FontSize(size).
			AttachTo(el, ui.AnchorRight, ui.AnchorLeft)
		raised(tip, paletteFor(c))
		tip.Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, l := range strings.Split(s, "\n") {
					cut := l
					if strings.ContainsRune(l, '/') {
						cut = startCut(c, l, size, rowTipMax)
					}
					ui.Text(c, cut).FontSize(size).SingleLine().Ellipsis("…").MaxWidth(rowTipMax)
				}
			})
		})
	})
}

const railFoot = 8

const rowTipMax = 360

func kbd(c *ui.Context, pal *palette, keys string) {
	ui.Row(c).Height(hKbd).MinWidth(hKbd).Padding(0, 5).Radius(rChip).Background(pal.kbd).Border(1, pal.kbdBorder).
		AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, keys).FontSize(fsCaption).FontWeight(wMedium).TextColor(pal.textMuted).SingleLine()
	})
}

func (a *App) sidebar(c *ui.Context, pal *palette, bar ui.TitleBar) {
	a.sbNeeds = nil
	if a.ck.loaded {
		a.sbNeeds = a.ck.needs()
	}
	ui.Row(c).Height(topBar).Shrink(0).AlignItems(ui.Center).Padding(0, 12, 0, lead(bar)).Gap(2).DragWindow().Children(func() {
		if runtime.GOOS == "darwin" {
			ui.Spacer(c)
		}
		iconButton(c, "hide-sidebar", sidebarIcon, a.tip(locales.SidebarHide(), "sidebar.toggle"), pal, a.toggleSidebar)
	})
	ui.Column(c.Key("sessions-wrap")).Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c.Key("sessions")).Grow(1).MinHeight(0).Padding(0, 10, railFoot, 10).DragWindow().Children(func() {
			a.railSearch(c, pal)
			a.railSections(c, pal)
			if a.set.SessionHistory {
				a.endedSections(c, pal)
			}
		})
	})
	ui.Box(c.Key("rail-foot-line")).Height(1).Shrink(0).Background(hairline(pal))
	a.fromPaneNotice(c, pal)
	ui.Column(c.Key("xfers")).Padding(0, 10, 0, 10).Shrink(0).Children(func() { a.transfersSection(c, pal) })
	a.usagePanel(c, pal)
	a.dockStrip(c, pal)
	a.sidebarFooter(c, pal)
}

func (a *App) groupView(c *ui.Context, pal *palette, g group, gi int, n *int) {
	id, key := g.project.ID, g.key()
	collapsed := a.prefs.Collapsed[key]
	needs := 0
	for _, s := range g.sessions {
		switch {
		case a.ck.loaded && !g.host.remote():
			needs += a.sessionNeeds(s)
		case s.Status == proto.Waiting:
			needs++
		}
	}
	top := float32(18)
	if gi == 0 {
		top = 12
	}
	inset := float32(rowInset)
	if pal.dark {
		inset++
	}
	hdr := ui.Row(c.Key("project-"+key)).Height(hControl).Margin(top, 0, 2, 0).Padding(0, 6, 0, inset).Gap(6).AlignItems(ui.Center).Radius(rRow)
	hovered := hdr.Hovered()
	renaming := id != "" && a.renamingProject == id
	if hdr.Clicked() && !renaming {
		a.toggleProject(key)
	}
	if !renaming {
		pointerTooltip(c, hdr, "tip-project-"+key, g.host.shortDir(g.project.Dir))
	}
	hdr.ContextMenu(func(m *ui.Menu) {
		if m.Item(locales.ActionNewSession()).Chosen() {
			a.newSessionOn(g.host, id)
		}
		if m.Item(locales.ActionOpenProject()).Chosen() {
			a.openProjectOn(g.host)
		}
		label := locales.SidebarCollapse()
		if collapsed {
			label = locales.SidebarExpand()
		}
		if m.Item(label).Chosen() {
			a.toggleProject(key)
		}
		if m.Item(locales.SessionRename()).Disabled(id == "").Chosen() {
			a.startProjectRename(id)
		}
		m.Separator()
		if g.host.remote() {
			m.Submenu(g.host.name, func(m *ui.Menu) { a.hostMenu(m, g.host) })
		}
		if m.Item(locales.SidebarCloseAllSessions()).Disabled(len(g.sessions) == 0).Chosen() {
			name, count := g.project.Name, len(g.sessions)
			a.confirm = &confirmation{
				open:    true,
				title:   locales.ConfirmCloseAllSessionsTitle(name),
				detail:  locales.ConfirmCloseAllSessionsDetail(count),
				action:  locales.SidebarCloseAllSessions(),
				destroy: true,
				run:     func() { a.closeAllSessions(g) },
			}
		}
		if m.Item(locales.SidebarCloseProjectMenu()).Disabled(id == "").Chosen() {
			name, count := g.project.Name, len(g.sessions)
			a.confirm = &confirmation{
				open:    true,
				title:   locales.ConfirmCloseTitle(name),
				detail:  locales.ConfirmCloseProjectDetail(count),
				action:  locales.SidebarCloseProject(),
				destroy: true,
				run:     func() { a.call(id, "project.close", proto.IDParams{ID: id}, nil) },
			}
		}
	})
	hdr.Children(func() {
		if renaming {
			in := renameInput(ui.TextInputBase(c.Key("rename"), &a.renameBuf).Grow(1).MinWidth(0).FontSize(fsSmall).FontWeight(wMedium).AutoFocus(), pal)
			if in.Shortcut(0, ui.KeyEscape) {
				a.renamingProject = ""
				a.focusTerminal()
			} else if in.Submitted() || (!in.Focused() && !in.Pressed() && in.Valid() && a.renameStarted(c)) {
				a.commitProjectRename()
			}
			return
		}
		oneLine(c, g.project.Name, fsSmall, wMedium).TextColor(pal.textFaint)
		if g.host.remote() {
			a.hostTag(c, pal, g.host)
		}
		chev := ui.Icon(c, chevronIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
		turn := chev.AnimateTo("turn", 90*(1-b2f(collapsed)), ui.Snappy)
		chev.Rotate(turn).Opacity(chev.Animate("shown", b2f(hovered || collapsed), dHoverOut))
		ui.Spacer(c)
		if g.first && g.host.remote() {
			a.hostState(c, pal, g.host)
		}
		if needs > 0 && collapsed {
			ui.Text(c, locales.SidebarNeedsYou(needs)).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.attnText).FontFeatures("tnum").SingleLine().Shrink(0)
		}
		{
			b := ui.ButtonBase(c.Key("add")).Size(20, 20).Radius(rRow).Center().Shrink(0).TextColor(pal.textFaint).Label(locales.NewSessionIn(g.project.Name)).Tooltip(a.tip(locales.ActionNewSession(), "session.new"))
			if b.Hovered() {
				b.Background(pal.rowHover).TextColor(pal.text)
			}
			b.Children(func() { ui.Icon(c, plusIcon).Size(14, 14) })
			if b.Clicked() {
				a.newSessionOn(g.host, id)
			}
		}
	})
	ordered, nested := worktreeOrder(g.sessions, a.railLetter)
	if collapsed {
		for _, s := range ordered {
			if s.ID == a.selected {
				a.sessionRow(c, pal, s, n, nested[s.ID])
			}
		}
		return
	}
	for _, s := range ordered {
		a.sessionRow(c, pal, s, n, nested[s.ID])
	}
}

func (a *App) sessionRow(c *ui.Context, pal *palette, s *proto.Session, n *int, nested bool) {
	if a.set.SidebarRows == "compact" && s.ID == a.selected && !(a.ck.open && a.loaded) {
		ui.Column(c.Key("blk-"+s.ID)).Radius(rPane).Background(pal.rowSelected).Padding(0, 0, 4, 0).Margin(0, 0, 2, 0).Children(func() {
			a.sessionRowIn(c, pal, s, n, nested, true)
		})
		return
	}
	a.sessionRowIn(c, pal, s, n, nested, false)
}

func (a *App) sessionRowIn(c *ui.Context, pal *palette, s *proto.Session, n *int, nested, block bool) {
	*n++
	index := *n
	selected := s.ID == a.selected
	lit := selected && !(a.ck.open && a.loaded)
	detailed := a.set.SidebarRows != "compact"
	h := float32(rowH)
	if detailed {
		h = rowH3
	}
	inset := float32(rowInset)
	if nested {
		inset += 14
	}
	row := ui.Row(c.Key(s.ID)).Height(h).Padding(0, 10, 0, inset).Gap(10).AlignItems(ui.Center).Radius(rRow).Margin(0, 0, 1, 0)
	hovered := row.Hovered()
	if pal.dark {
		row.Border(1, ui.Transparent)
	}
	bg := ui.Transparent
	if a.sb.on && a.sb.cursor == s.ID {
		row.Border(1.5, pal.accent)
	}
	switch {
	case block:
	case lit:
		bg = pal.rowSelected
		chosen(row, pal)
	case hovered:
		bg = pal.rowHover
	}
	row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: dHoverOut}))
	if h := a.hostOf(s.ID); h.remote() && h.conn != connReady {
		row.Opacity(0.55)
	}
	if row.Pressed() || row.Clicked() {
		if a.ck.open {
			a.closeCockpit()
		}
		if !selected {
			a.selectSession(s.ID)
		}
	}
	if row.DoubleClicked() {
		a.startRename(s.ID)
	}
	tip := a.hostOf(s.ID).shortDir(s.WorkDir())
	if s.Process != "" {
		tip = s.Process + " · " + tip
	}
	if s.Message != "" {
		tip = s.Message + "\n" + tip
	}
	g := sessionGit(s)
	if g != nil {
		tip += "\n" + gitSummary(g)
	}
	if a.renaming != s.ID {
		rowTooltip(c, row, "tip-"+s.ID, tip)
	}
	row.ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, s) })
	row.Children(func() {
		if col, ok := a.accentColor(pal.dark, s.Accent); ok {
			accentBar(c, "accent", col, 8)
		}
		if a.renaming == s.ID {
			in := renameInput(ui.TextInputBase(c.Key("rename"), &a.renameBuf).Grow(1).MinWidth(0).FontSize(fsBody).AutoFocus().
				Placeholder(s.DisplayName(a.set.SessionName)), pal)
			if in.Submitted() || in.Shortcut(0, ui.KeyEscape) {
				if in.Shortcut(0, ui.KeyEscape) {
					a.renaming = ""
					a.focusTerminal()
				} else {
					a.commitRename()
				}
			} else if !in.Focused() && !in.Pressed() && in.Valid() && a.renameStarted(c) {
				a.commitRename()
			}
			return
		}
		letter := a.railLetter(s)
		name := func(room float32) {
			full := a.railTitle(s, nested)
			if letter != "" {
				attemptChip(c, pal, letter)
			}
			weight := wMedium
			if s.Unread || lit && detailed {
				weight = wSemibold
			}
			if nested && room > 0 && natural(c, full, fsBody, weight) > room {
				if i := strings.LastIndexByte(full, '/'); i >= 0 && i+1 < len(full) {
					full = full[i+1:]
				}
			}
			shown := midCut(c, full, fsBody, weight, room)
			name := ui.Text(c, shown).FontSize(fsBody).FontWeight(weight).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(pal.text)
			if shown != full || nested {
				tip := full
				if nested {
					tip = a.railTitle(s, true) + "\n" + a.railName(s)
				}
				name.Tooltip(tip)
			}
			if s.Status == proto.Exited && !s.Unread {
				name.TextColor(pal.textMuted)
			}
			if m := a.railMark(s); m != "" {
				ui.Text(c, "· "+m).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Shrink(0).
					Tooltip(locales.SidebarSameName())
			}
		}
		mark := func() {
			if a.sessionMarked(s) {
				statusIconP(c.Key("sess-mark-"+s.ID), pal, s.Status, s.Unread, s.Progress, 14)
			} else {
				ui.Box(c).Size(14, 14).Shrink(0)
			}
		}
		whenText := ago(s.Since, c.Now())
		if index <= 9 && a.cmdHeld(c) {
			whenText = glyphs(fmt.Sprintf("CmdOrCtrl+%d", index))
		}
		when := func() {
			if index <= 9 && a.cmdHeld(c) {
				ui.Text(c, glyphs(fmt.Sprintf("CmdOrCtrl+%d", index))).FontSize(fsSmall).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine().Shrink(0)
			} else {
				ui.Text(c, ago(s.Since, c.Now())).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
			}
		}
		if detailed {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				line1 := ui.Row(c.Key("line1")).Gap(sp2).AlignItems(ui.Center)
				room := float32(0)
				if b := line1.Bounds(); b.W > 0 {
					room = b.W - natural(c, whenText, fsSmall, 0) - 14 - 3*sp2
					if nested {
						room -= 12 + sp2
					}
					if letter != "" {
						room -= attemptChipW + sp2
					}
					if m := a.railMark(s); m != "" {
						room -= natural(c, "· "+m, fsSmall, 0) + sp2
					}
				}
				line1.Children(func() {
					mark()
					if nested {
						ui.Icon(c, branchIcon).Size(12, 12).TextColor(pal.textMuted).Shrink(0)
					}
					name(room)
					ui.Spacer(c)
					when()
				})
				verb, line2, msg, line3 := a.sessionLines(s, g, nested)
				ui.Column(c).Gap(2).Padding(0, 0, 0, 14+sp2).MinWidth(0).Children(func() {
					if verb != "" {
						ui.Row(c).Gap(4).MinWidth(0).Children(func() {
							ui.Text(c, verb).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.attnText).SingleLine().Shrink(0)
							ui.Text(c, flat(line2)).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
						})
					} else {
						t := ui.Text(c, flat(line2)).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0)
						if msg {
							t.FontWeight(wMedium)
						}
					}
					ui.Text(c, flat(line3)).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Ellipsis("…").MinWidth(0)
				})
			})
		} else {
			a.layoutGlyph(c, pal, s, 16)
			if nested {
				ui.Icon(c, branchIcon).Size(12, 12).TextColor(pal.textMuted).Shrink(0)
			}
			name(0)
			if h := a.hostOf(s.ID); h.remote() {
				ui.Text(c, h.name).FontSize(fsSmall).TextColor(pal.text4).SingleLine().Ellipsis("…").Shrink(3).MinWidth(24).MaxWidth(120)
			}
			ui.Spacer(c)
			if index <= 9 && a.cmdHeld(c) {
				when()
			} else if np := len(s.Panes); np > 0 {
				ui.Text(c, strconv.Itoa(np)).FontSize(fsSmall).TextColor(pal.text4).FontFeatures("tnum").SingleLine().Shrink(0)
			}
		}
	})
	if detailed || block {
		a.railRows(c, pal, s)
	}
}

func (a *App) renameStarted(c *ui.Context) bool {
	if a.renameFrames < 3 {
		a.renameFrames++
		c.Invalidate()
		return false
	}
	return true
}

func (a *App) sessionMenu(m *ui.Menu, s *proto.Session) {
	id := s.ID
	if a.menuShortcut(m.Item(locales.SessionRename()), "session.rename").Chosen() {
		a.startRename(id)
	}
	a.accentMenu(m, a.seenDark, s.Accent, func(v string) { a.setSessionAccent(id, v) })
	if s.Status == proto.Exited {
		if m.Item(locales.CommonRestart()).Chosen() {
			a.restartSession(id)
		}
	}
	if s.Unread {
		if m.Item(locales.SessionMarkRead()).Chosen() {
			a.call(id, "view", proto.ViewParams{ID: id}, func(error) { a.hostOf(id).viewSent = nil; a.reportView() })
		}
	}
	h := a.hostOf(id)
	if !h.remote() && len(a.hosts) > 1 {
		for _, o := range a.hosts[1:] {
			if m.Item(locales.NewPaneOn(o.name)).Disabled(o.conn != connReady).Chosen() {
				name := o.name
				a.defer_(func() { a.newPaneOn(a.session(id), name) })
			}
		}
	}
	m.Submenu(locales.SessionMoveToProject(), func(m *ui.Menu) {
		grouped := false
		for _, p := range a.projectsOf(h) {
			grouped = grouped || a.defaultProject(&p)
			if m.Item(p.Name).Checked(p.ID == s.Project).Disabled(p.ID == s.Project).Chosen() {
				pid := p.ID
				a.defer_(func() { a.moveSession(id, pid) })
			}
		}
		if !grouped && m.Item(locales.SpaceNone()).Chosen() {
			a.defer_(func() { a.moveSession(id, "sessions") })
		}
		m.Separator()
		if m.Item(locales.SpaceNew()).Chosen() {
			a.defer_(func() { a.newProjectFor(id) })
		}
	})
	m.Separator()
	if m.Item(locales.SessionCopyId()).Chosen() {
		a.copyText = id
	}
	if m.Item(locales.SessionCopyDirectory()).Disabled(s.WorkDir() == "").Chosen() {
		a.copyText = s.WorkDir()
	}
	if m.Item(locales.SessionRevealIn(fileManager())).Disabled(s.WorkDir() == "" || h.remote()).Chosen() {
		a.openLink(id, s.WorkDir())
	}
	m.Separator()
	if a.menuShortcut(m.Item(locales.ActionCloseSession()), "session.close").Chosen() {
		a.defer_(func() { a.closeSession(id, true) })
	}
}

func (a *App) sidebarFooter(c *ui.Context, pal *palette) {
	ui.Row(c).Height(44).Shrink(0).Padding(0, 10, 4, 10).Gap(2).AlignItems(ui.Center).DragWindow().Children(func() {
		a.machineButton(c, pal)
		ui.Spacer(c)
		if a.local().conn == connReady && a.daemonStale() {
			a.restartChip(c, pal)
		}
		usageTip := locales.UsageShow()
		if a.usageOpen {
			usageTip = locales.UsageHide()
		}
		iconButton(c, "usage", usageIcon, usageTip, pal, a.toggleUsage)
		iconButton(c, "settings", gearIcon, a.tip(locales.SettingsTitle(), "settings.open"), pal, func() { a.openSettings("") })
	})
}

func (a *App) machineButton(c *ui.Context, pal *palette) {
	h := a.local()
	dot, state := pal.done, ""
	switch h.conn {
	case connReady:
	case connConnecting:
		dot, state = pal.textFaint, locales.StatusConnecting()
	default:
		dot, state = pal.danger, locales.StatusDisconnected()
	}
	name := machineName(h)
	tip := name
	if state != "" {
		tip += " · " + state
	}
	b := ui.ButtonBase(c.Key("machine")).Height(hControl).Padding(0, 8).Gap(8).Radius(rControl).AlignItems(ui.Center).Shrink(1).MinWidth(0).
		Label(name).Tooltip(tip)
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	if b.Clicked() {
		c.Invalidate()
		a.openSettings("hosts")
	}
	b.ContextMenu(func(m *ui.Menu) {
		for _, o := range a.hosts {
			if o.remote() {
				m.Submenu(o.name, func(m *ui.Menu) { a.hostMenu(m, o) })
			}
		}
	})
	b.Children(func() {
		ui.Box(c).Size(7, 7).Radius(3.5).Background(dot).Shrink(0)
		oneLine(c, name, fsBody, wMedium).TextColor(pal.text)
		if more := len(a.hosts) - 1; more > 0 {
			ui.Text(c, locales.SidebarAndMore(more)).FontSize(fsBody).TextColor(pal.textFaint).SingleLine().Shrink(0)
		}
		if state != "" {
			ui.Text(c, state).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Shrink(0)
		}
		ui.Icon(c, chevronIcon).Size(12, 12).TextColor(pal.textFaint).Rotate(90).Shrink(0)
	})
}

func machineName(h *host) string {
	if h.remote() {
		return h.name
	}
	name := h.info.Hostname
	if name == "" {
		name, _ = os.Hostname()
	}
	if i := strings.IndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return h.label()
	}
	return name
}

func (a *App) restartChip(c *ui.Context, pal *palette) {
	b := ui.ButtonBase(c.Key("chip-restart")).Height(hControlSm).Padding(0, 8, 0, 8).Gap(6).Radius(rRow).AlignItems(ui.Center).
		Label(locales.CommonRestartService()).Tooltip(locales.UpdateRestartTip())
	if b.Hovered() {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(pal.attention)
		ui.Text(c, locales.CommonRestartService()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.attnText).SingleLine()
	})
	if b.Clicked() {
		a.offerRestart()
	}
}

func ago(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	d := now.Sub(t)
	unit := 7 * 24 * time.Hour
	switch {
	case d < 10*time.Minute:
		unit = time.Minute
	case d < time.Hour:
		unit = 5 * time.Minute
	case d < 24*time.Hour:
		unit = time.Hour
	case d < 7*24*time.Hour:
		unit = 24 * time.Hour
	}
	if due := t.Add((max(d, 0)/unit + 1) * unit); agoDue.IsZero() || due.Before(agoDue) {
		agoDue = due
	}
	switch {
	case d < time.Minute:
		return locales.AgoNow()
	case d < time.Hour:
		return locales.AgoMinutes(int(d / unit * unit / time.Minute))
	case d < 24*time.Hour:
		return locales.AgoHours(int(d / time.Hour))
	case d < 7*24*time.Hour:
		return locales.AgoDays(int(d / (24 * time.Hour)))
	}
	return locales.AgoWeeks(int(d / (7 * 24 * time.Hour)))
}

var agoDue time.Time

const statusDone proto.Status = "done"

func statusIcon(c *ui.Context, pal *palette, st proto.Status, unread bool, size float32) ui.Element {
	return statusIconP(c, pal, st, unread, -1, size)
}

func statusIconP(c *ui.Context, pal *palette, st proto.Status, unread bool, progress int, size float32) ui.Element {
	box := ui.Box(c).Size(size, size).Shrink(0)
	switch {
	case st == proto.Working:
		box.Label(locales.StatusWorking())
	case st == proto.Waiting:
		box.Label(locales.StatusNeedsYou())
	case st == proto.Exited:
		box.Label(locales.StatusExited())
	case st == proto.Failed:
		box.Label(locales.StatusFailed())
	case unread, st == statusDone:
		box.Label(locales.StatusDone())
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := min(r.W, r.H)/2 - 1
		switch {
		case st == proto.Working && progress >= 0:
			var track ui.Path
			track.Circle(cx, cy, rad)
			p.StrokePath(&track, 1.7, pal.work.Alpha(0.25))
			p.Transform(ui.Rotation(-90), cx, cy, func() {
				var arc ui.Path
				arc.Circle(cx, cy, rad)
				p.StrokePath(arc.Trim(0, max(0.02, float32(progress)/100)), 1.7, pal.work)
			})
		case st == proto.Working:
			var track ui.Path
			track.Circle(cx, cy, rad)
			p.StrokePath(&track, 1.7, pal.work.Alpha(0.25))
			p.Transform(ui.Rotation(-90), cx, cy, func() {
				var arc ui.Path
				arc.Circle(cx, cy, rad)
				p.StrokePath(arc.Trim(0, 0.35), 1.7, pal.work)
			})
		case st == proto.Waiting:
			var ring ui.Path
			ring.Circle(cx, cy, rad)
			p.StrokePath(&ring, 1.7, pal.attention)
			var dot ui.Path
			dot.Circle(cx, cy, rad*0.42)
			p.FillPath(&dot, pal.attention)
		case st == proto.Failed:
			var disc ui.Path
			disc.Circle(cx, cy, rad+0.5)
			col := pal.danger
			if !unread {
				col = pal.danger.Alpha(0.75)
			}
			p.FillPath(&disc, col)
			p.Line(cx, cy-rad*0.45, cx, cy+rad*0.08, 1.7, pal.onDone)
			var dot ui.Path
			dot.Circle(cx, cy+rad*0.42, 1)
			p.FillPath(&dot, pal.onDone)
		case st == proto.Exited:
			col := pal.textFaint
			if unread {
				col = pal.danger
			}
			var ring ui.Path
			ring.Circle(cx, cy, rad)
			p.StrokePath(&ring, 1.5, col)
			k := rad * 0.38
			p.Line(cx-k, cy-k, cx+k, cy+k, 1.5, col)
			p.Line(cx+k, cy-k, cx-k, cy+k, 1.5, col)
		case unread, st == statusDone:
			check := (&ui.Path{}).MoveTo(cx-rad*0.62, cy+0.3).LineTo(cx-rad*0.14, cy+rad*0.52).LineTo(cx+rad*0.66, cy-rad*0.48)
			p.StrokePath(check, 1.6, pal.done)
		default:
			var ring ui.Path
			ring.Circle(cx, cy, max(rad*0.5, 3))
			p.StrokePath(&ring, 1.5, pal.textFaint)
		}
	})
	return box
}

func (a *App) workSession() *proto.Session {
	s := a.session(a.selected)
	if s == nil || a.hostOf(s.ID).conn == connVersion || !a.loaded {
		return nil
	}
	return s
}

func (a *App) card(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	on := a.ck.open && a.loaded
	stack := ui.Box(c.Key("card-stack")).Grow(1).MinHeight(0).Bind(a.paneRef("card-stack"))
	stack.Draw(func(p *ui.Painter, _ ui.Rect) {
		if s := p.Scale(); s > 0 && s != a.paintScale {
			a.paintScale = s
			a.win.Invalidate()
		}
	})
	if a.workSession() == nil {
		a.reportGrid(c, a.local(), a.paneRef("card-stack").Bounds(c))
	}
	move := motionQuick
	if on {
		move = motionBase
	}
	k := stack.AnimateTo("agents", b2f(on), move)
	h := stack.Bounds().H
	stack.Children(func() {
		if k < 1 {
			ui.Column(c.Key("work")).Absolute().Left(0).Top(0).Right(0).Bottom(0).AlignItems(ui.Stretch).Children(func() {
				a.workCard(c, pal, bar, shown)
			})
		}
		if k > 0 {
			over := ui.Column(c.Key("agents")).Absolute().Left(0).Top(0).Right(0).Bottom(0).AlignItems(ui.Stretch)
			if k < 1 {
				over.Cache().Opacity(k).Translate(0, 8*(1-k))
				if !on {
					over.PassThrough()
				}
			}
			over.Children(func() { a.cockpitCard(c, pal, bar, shown) })
		}
		a.dropView(c, pal, stack, h)
		a.popupView(c, pal, stack)
		a.pipView(c, pal)
		a.tourView(c, pal)
	})
}

func (a *App) workCard(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32) {
	s := a.session(a.selected)
	h := a.local()
	if s != nil {
		h = a.hostOf(s.ID)
	}
	a.stageShown = false
	if s := a.workSession(); s != nil {
		s = a.shownSession(c, s)
		a.stageShown = true
		a.stageBar(c, pal, bar, shown, s)
		v := a.viewOf(s)
		if v == nil {
			a.panes(c, pal, bar, shown, s, true)
			return
		}
		row := ui.Row(c.Key("with-side")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Bind(a.paneRef("with-side"))
		w := a.side.rowW
		row.Children(func() {
			ui.Column(c.Key("panes")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				a.panes(c, pal, bar, shown, s, v.full)
			})
			if v.full {
				pw := min(w, max(w-2*lookInset, 320), lookPanelMax)
				veil := ui.Box(c.Key("look-veil")).Absolute().Left(0).Top(0).Bottom(0).Width(w).Radius(14).Background(pal.overlay.Alpha(0.5))
				if veil.Clicked() {
					sid := s.ID
					a.defer_(func() { a.closeView(a.session(sid)) })
				}
				ui.Row(c.Key("look-over")).Absolute().Left((w - pw) / 2).Top(lookInset / 2).Bottom(lookInset / 2).Width(pw).AlignItems(ui.Stretch).Children(func() {
					a.viewerCard(c, pal, s, v, pw)
				})
				return
			}
			dw := a.drawerWidth(w)
			if pane := a.paneRef(a.focusOf(s)); !pane.Focused(c) && c.Shortcut(0, ui.KeyEscape) {
				sid := s.ID
				a.defer_(func() {
					a.closeView(a.session(sid))
					a.focusTerminal()
				})
			}
			ui.Row(c.Key("drawer")).Absolute().Right(0).Top(0).Bottom(0).Width(min(w, dw+paneGap)).AlignItems(ui.Stretch).Children(func() {
				if dw < w {
					a.sideEdge(c, pal, w)
				}
				a.viewerCard(c, pal, s, v, dw)
			})
		})
		return
	}
	card := paned(ui.Column(c).Grow(1).MinHeight(0).Radius(rPane).Background(pal.card), pal).Clip()
	card.Children(func() {
		left := a.chrome.headerPad
		ui.Row(c).Height(headerH).Shrink(0).AlignItems(ui.Center).Padding(0, 10, 0, left).DragWindow().Children(func() {
			if shown < 0.5 {
				ui.Row(c).Absolute().Left(a.chrome.buttonsLeft(bar)).Top(0).Bottom(0).AlignItems(ui.Center).Gap(2).Opacity(1 - 2*shown).Children(func() {
					iconButton(c, "show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
					iconButton(c, "new-session-2", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
				})
			}
			ui.Text(c, "guios").FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text).SingleLine()
			ui.Spacer(c)
			a.controlsRoom(c, 0)
		})
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			switch {
			case h.conn == connVersion && h.remote():
				a.message(c, pal, locales.HostVersionTitle(h.name), a.hostVersionDetail(h), locales.HostUpdateAction(h.name), func() { a.offerHostUpdate(h) })
			case h.conn == connVersion:
				a.message(c, pal, locales.UpdatedTitle(), locales.UpdatedDetail(), locales.CommonRestartService(), a.restartDaemon)
			case h.conn == connFailed && h.cl == nil && !h.remote():
				a.message(c, pal, locales.ConnCantReach(), h.err, locales.CommonTryAgain(), func() { h.retries = 0; h.conn = connConnecting; a.connect() })
			case !a.loaded:
				ui.Column(c).Fill().Center().Children(func() {
					ui.Spinner(c).Label(locales.StatusConnectingLabel())
				})
			default:
				a.emptyState(c, pal)
			}
		})
	})
}

func (a *App) message(c *ui.Context, pal *palette, title, detail, action string, fn func()) {
	var actions func()
	if action != "" {
		actions = func() {
			if button(c, "msg-action", action, "", true, pal) {
				fn()
			}
		}
	}
	emptyBlock(c, pal, nil, title, detail, true, actions)
}

func (a *App) emptyState(c *ui.Context, pal *palette) {
	ui.Column(c).Fill().Center().Padding(sp6).Children(func() {
		a.tilly(c, pal, "empty-tilly", 96, nil)
		ui.Text(c, locales.EmptyTitle()).FontSize(fsDisplay).FontWeight(wSemibold).TextColor(pal.text).
			TextAlign(ui.Center).MaxWidth(measure).MaxLines(2).Margin(sp4, 0, 0, 0)
		ui.Text(c, locales.EmptyDetail()).FontSize(fsBody).TextColor(pal.textMuted).TextAlign(ui.Center).
			MaxWidth(measure).LineHeight(1.45).MaxLines(2).Margin(sp2, 0, 0, 0)
		cards := []struct {
			key, label, action string
			icon               *ui.SVG
		}{
			{"empty-agent", locales.EmptyCardAgent(), "agents.new", agentsIcon},
			{"empty-folder", locales.EmptyCardFolder(), "project.open", folderIcon},
			{"empty-machine", locales.EmptyCardMachine(), "host.add", machineIcon},
			{"empty-resume", locales.EmptyCardResume(), "conversation.resume", revertIcon},
		}
		cols := 2
		if a.side.rowW < emptyGridW+2*sp6 {
			cols = 1
		}
		compact := a.side.rowW < 2*sp6+emptyGridW/2
		ui.Column(c).Gap(sp2).Margin(sp6, 0, 0, 0).Width(emptyGridW).MaxWidthPercent(100).Shrink(1).Children(func() {
			for row := 0; row < len(cards); row += cols {
				ui.Row(c).Gap(sp2).Children(func() {
					for _, cd := range cards[row : row+cols] {
						if startCard(c, pal, cd.key, cd.label, a.keys(cd.action), cd.icon, compact) {
							a.run(cd.action, nil)
						}
					}
				})
			}
		})
	})
}

const emptyGridW = 600

func startCard(c *ui.Context, pal *palette, key, label, keys string, icon *ui.SVG, compact bool) bool {
	b := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Height(hRow2+sp4).Padding(0, sp4).Gap(sp3).
		Radius(rCard).AlignItems(ui.Center).Label(label)
	base := pal.popover
	if !pal.dark {
		base = pal.sidebar
	}
	bg := base
	switch {
	case b.Pressed():
		bg = pressedQuiet(pal).Over(base)
	case b.Hovered():
		bg = pal.rowHover.Over(base)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: dHoverOut})).Border(1, pal.cardBorder)
	b.Children(func() {
		ui.Box(c).Size(hControl, hControl).Radius(rControl).Center().Background(pal.accent.Alpha(0.14)).TextColor(pal.accentText).Shrink(0).Children(func() {
			ui.Icon(c, icon).Size(16, 16)
		})
		if compact {
			ui.Column(c).Gap(sp1).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Start).Children(func() {
				oneLine(c, label, fsBody, wMedium).TextColor(pal.text)
				if keys != "" {
					kbd(c, pal, keys)
				}
			})
			return
		}
		oneLine(c, label, fsBody, wMedium).TextColor(pal.text)
		ui.Spacer(c)
		if keys != "" {
			kbd(c, pal, keys)
		}
	})
	return b.Clicked()
}

const cmdHintDelay = 350 * time.Millisecond

func (a *App) cmdHeld(c *ui.Context) bool {
	if c.Modifiers() != ui.Cmd {
		a.cmdAt = time.Time{}
		return false
	}
	if a.cmdAt.IsZero() {
		a.cmdAt = c.Now()
	}
	if d := c.Now().Sub(a.cmdAt); d < cmdHintDelay {
		c.After(cmdHintDelay - d)
		return false
	}
	return true
}

func (a *App) toastBox() *ui.Rect {
	ck := &a.ck
	if !ck.open || ck.cardRect.W <= 0 {
		return nil
	}
	if r := ck.fleetRect; r.W >= 220 {
		return &r
	}
	r := ck.cardRect
	r.H -= hRow + sp4
	if w := float32(dialogW) + 2*sp4; r.W > w {
		r.X += r.W - w
		r.W = w
	}
	return &r
}
