package app

import (
	"image/color"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/cellstr"
)

func workspacePillFg(active bool, pal *chromekit.Palette, ground color.Color) color.Color {
	if active {
		return theme.Readable(pal.Accent, ground)
	}
	return theme.Readable(pal.FgDim, ground)
}

func dockStripArrowFg(pal *chromekit.Palette) color.Color {
	return theme.Readable(pal.FgDim, pal.Canvas)
}

func workspacePill(label string, active, dragged bool, t *config.DockTabsConfig, pal *chromekit.Palette, caps dockCaps, ink, stateGround color.Color) string {
	fg, ground := tabColor(t.InactiveFg, pal), tabColor(t.InactiveBg, pal)
	if active {
		fg, ground = tabColor(t.ActiveFg, pal), tabColor(t.ActiveBg, pal)
	}
	if ground == nil {
		ground = pal.Panel
	}
	if stateGround != nil {
		fg, ground = nil, stateGround
	}
	if fg == nil {
		fg = workspacePillFg(active, pal, ground)
	}
	if dragged {
		ground = pal.Surface
	}
	if ink != nil {
		fg = ink
	}
	body := sidebarStyle(ground, fg)
	if active {
		body = body.Bold(true)
		if t.Underlined() {
			body = body.Underline(true)
		}
	} else if t.InactiveBold {
		body = body.Bold(true)
	}
	return capTab(body.Render(" "+label+" "), ground, caps)
}

func capTab(tab string, ground color.Color, caps dockCaps) string {
	lc, rc := caps.Left, caps.Right
	if lc == "" && rc == "" {
		return tab
	}
	if ground == nil || chromekit.IsNoColor(ground) {
		return strings.Repeat(" ", lipgloss.Width(lc)) + tab + strings.Repeat(" ", lipgloss.Width(rc))
	}
	return coloredText(ground, lc) + tab + coloredText(ground, rc)
}

func tabColor(s string, pal *chromekit.Palette) color.Color {
	return theme.ConfigColorOn(s, pal)
}

func flatWorkspaceTab(label string, active, dragged bool, t *config.DockTabsConfig, pal *chromekit.Palette, caps dockCaps, ink, stateGround color.Color) string {
	tab, ground := flatTabBody(label, active, dragged, t, pal, ink, stateGround)
	if !t.Caps {
		return tab
	}
	return capTab(tab, ground, caps)
}

func flatTabBody(label string, active, dragged bool, t *config.DockTabsConfig, pal *chromekit.Palette, ink, stateGround color.Color) (string, color.Color) {
	fg, bg, bold := tabColor(t.InactiveFg, pal), tabColor(t.InactiveBg, pal), t.InactiveBold
	if stateGround != nil {
		fg, bg = nil, stateGround
	}
	if ink != nil {
		fg = ink
	}
	if active {
		fg, bg, bold = tabColor(t.ActiveFg, pal), tabColor(t.ActiveBg, pal), t.ActiveBold
	}
	st := lipgloss.NewStyle()
	onAccent := false
	switch {
	case dragged:
		bg = pal.Surface
	case active && bg == nil:
		onAccent = true
		bold = true
		if fg == nil && theme.Depth() == chromekit.Depth16 {
			st = st.Bold(true).Foreground(pal.Accent).Reverse(true)
			if t.Underlined() {
				st = st.Underline(true)
			}
			return st.Render(" " + label + " "), nil
		}
		bg = pal.Accent
	}
	if fg == nil {
		switch {
		case !active:
			fg = theme.Readable(pal.FgDim, groundOr(bg, pal.Canvas))
		case dragged:
			fg = theme.Readable(pal.Accent, bg)
		case onAccent:
			fg = theme.Readable(pal.PillFg, bg)
		default:
			fg = theme.Readable(pal.Fg, bg)
		}
	}
	st = st.Bold(bold).Foreground(fg)
	if active && t.Underlined() {
		st = st.Underline(true)
	}
	if bg != nil {
		st = st.Background(bg)
	}
	return st.Render(" " + label + " "), bg
}

func groundOr(c, fallback color.Color) color.Color {
	if c == nil {
		return fallback
	}
	return c
}

func dockTabGapText(t *config.DockTabsConfig, pal *chromekit.Palette) string {
	if !t.Flat() || t.Separator == "" {
		return strings.Repeat(" ", dockWorkspacePillGap)
	}
	if fg := tabColor(t.SeparatorFg, pal); fg != nil {
		return coloredText(fg, t.Separator)
	}
	return t.Separator
}

func dockTab(t *config.DockTabsConfig, label string, active, dragged bool, state dockTabState, accent string, pal *chromekit.Palette, caps dockCaps) string {
	var ink, ground color.Color
	if !active {
		ink, ground = dockTabStateColors(t, state, pal)
		if ink == nil && ground == nil {
			if a, ok := ParseAccent(accent); ok {
				ground = a.RGB()
			}
		}
	}
	if t.Flat() {
		return flatWorkspaceTab(label, active, dragged, t, pal, caps, ink, ground)
	}
	return workspacePill(label, active, dragged, t, pal, caps, ink, ground)
}

func dockTabStateColors(t *config.DockTabsConfig, state dockTabState, pal *chromekit.Palette) (ink, ground color.Color) {
	switch state {
	case dockTabAttention:
		return tabColor(t.AttentionFg, pal), tabColor(t.AttentionBg, pal)
	case dockTabWorking:
		return tabColor(t.WorkingFg, pal), tabColor(t.WorkingBg, pal)
	case dockTabDone:
		return tabColor(t.DoneFg, pal), tabColor(t.DoneBg, pal)
	}
	return nil, nil
}

type dockCaps struct{ Left, Right string }

func dockCapsOf(s *config.Settings) dockCaps {
	return dockCaps{s.GetDockWorkspaceCapLeft(), s.GetDockWorkspaceCapRight()}
}

type dockStripKey struct {
	pills []dockWorkspaceTab
	tabs  config.DockTabsConfig
	look  dockStripLook
}

type dockStripLook struct {
	pal       *chromekit.Palette
	depth     chromekit.Depth
	caps      dockCaps
	moreLeft  string
	moreRight string
	add       dockWorkspaceTab
	hasAdd    bool
	moreL     bool
	moreR     bool
	scrolls   bool
	inner     int
}

func (k *dockStripKey) same(o *dockStripKey) bool {
	return k.look == o.look && slices.Equal(k.pills, o.pills) &&
		reflect.DeepEqual(&k.tabs, &o.tabs)
}

func newDockStripKey(s dockWorkspaceStrip, tabs config.DockTabsConfig, look dockStripLook) dockStripKey {
	look.moreL, look.moreR, look.scrolls, look.inner = s.MoreLeft, s.MoreRight, s.Scrolls, s.Inner
	if s.Add != nil {
		look.add, look.hasAdd = *s.Add, true
	}
	return dockStripKey{pills: s.Pills, tabs: tabs, look: look}
}

func (k dockStripKey) clone() dockStripKey {
	k.pills = slices.Clone(k.pills)
	if k.tabs.ActiveUnderline != nil {
		u := *k.tabs.ActiveUnderline
		k.tabs.ActiveUnderline = &u
	}
	k.tabs.NumberGlyphs = slices.Clone(k.tabs.NumberGlyphs)
	return k
}

type dockStripDrawn struct {
	text   string
	hits   []dockWorkspaceHit
	arrows []dockWorkspaceArrowHit
}

type dockStripMemo struct {
	ok    bool
	key   dockStripKey
	drawn dockStripDrawn
	next  dockStripKey
}

func (m *OS) renderDockWorkspaceStrip(s dockWorkspaceStrip, startX int) string {
	m.dockWorkspaceHits = m.dockWorkspaceHits[:0]
	m.dockWorkspaceArrowHits = m.dockWorkspaceArrowHits[:0]
	if len(s.Pills) == 0 && s.Add == nil {
		return ""
	}
	memo := &m.dockStrip
	memo.next = newDockStripKey(s, m.dockTabs(), dockStripLook{
		pal: m.surfaceUIPtr(surfaceDock), depth: theme.Depth(), caps: dockCapsOf(&m.Settings),
		moreLeft: m.Settings.GetDockWorkspaceMoreLeft(), moreRight: m.Settings.GetDockWorkspaceMoreRight(),
	})
	if !memo.ok || !memo.key.same(&memo.next) {
		memo.key, memo.drawn, memo.ok = memo.next.clone(), drawDockWorkspaceStrip(&memo.next), true
	}
	y := m.GetDockbarContentYPosition()
	for _, h := range memo.drawn.hits {
		h.X0, h.X1, h.Y = h.X0+startX, h.X1+startX, y
		m.dockWorkspaceHits = append(m.dockWorkspaceHits, h)
	}
	for _, h := range memo.drawn.arrows {
		h.X0, h.X1, h.Y = h.X0+startX, h.X1+startX, y
		m.dockWorkspaceArrowHits = append(m.dockWorkspaceArrowHits, h)
	}
	return memo.drawn.text
}

func drawDockWorkspaceStrip(k *dockStripKey) dockStripDrawn {
	l, pal, style := &k.look, k.look.pal, &k.tabs
	var d dockStripDrawn
	arrowFg := dockStripArrowFg(pal)

	var b strings.Builder
	b.WriteString(" ")
	x := 1

	gutter := func(glyph string, live bool, delta int) {
		if !l.scrolls {
			return
		}
		if live {
			b.WriteString(coloredText(arrowFg, glyph))
			b.WriteString(" ")
			d.arrows = append(d.arrows, dockWorkspaceArrowHit{
				X0: x, X1: x + dockWorkspaceArrowWidth, Delta: delta,
			})
		} else {
			b.WriteString(strings.Repeat(" ", dockWorkspaceArrowWidth))
		}
		x += dockWorkspaceArrowWidth
	}

	gutter(l.moreLeft, l.moreL, -1)

	drawn := 0
	gapText := dockTabGapText(style, pal)
	for i, t := range k.pills {
		if i > 0 {
			b.WriteString(gapText)
			x, drawn = x+t.Gap, drawn+t.Gap
		}
		b.WriteString(dockTab(style, t.Label, t.Active, t.Dragged, t.State, t.Accent, pal, l.caps))
		d.hits = append(d.hits, dockWorkspaceHit{X0: x, X1: x + t.Width, Workspace: t.Workspace})
		x, drawn = x+t.Width, drawn+t.Width
	}
	if l.scrolls && drawn < l.inner {
		b.WriteString(strings.Repeat(" ", l.inner-drawn))
		x += l.inner - drawn
	}

	gutter(l.moreRight, l.moreR, 1)

	if l.hasAdd {
		if len(k.pills) > 0 {
			b.WriteString(gapText)
			x += l.add.Gap
		}
		b.WriteString(dockTab(style, l.add.Label, false, false, dockTabQuiet, "", pal, l.caps))
		d.hits = append(d.hits, dockWorkspaceHit{X0: x, X1: x + l.add.Width, Workspace: 0})
	}
	d.text = b.String()
	return d
}

func (m *OS) renderDock() *lipgloss.Layer {
	fullDock, dockbarYPos := m.renderDockString()
	return m.dockLayer.layer("dock", fullDock, 0, dockbarYPos, config.ZIndexDock)
}

func (m *OS) renderDockString() (string, int) {
	m.ensureDockPlan()
	layout := m.CalculateDockLayout()
	pal := m.surfaceUIPtr(surfaceDock)

	sysInfoStyle := foregroundStyle(pal.FgMute).MarginRight(2)

	modeColor := layout.ModeInfo.Color
	styledModeText := ""
	if layout.ModeLabel != "" {
		if theme.Depth() == chromekit.Depth16 {
			styledModeText = foregroundStyle(modeColor).Reverse(true).Bold(true).Render(layout.ModeLabel)
		} else {
			styledModeText = sgrRun(sgrStyle{fg: theme.ContrastText(modeColor), bg: modeColor, bold: true}, layout.ModeLabel, "", 0, "")
		}
		if lc, rc := m.Settings.GetDockModeCapLeft(), m.Settings.GetDockModeCapRight(); lc != "" && rc != "" {
			styledModeText = sgrFg(modeColor, lc) + styledModeText + sgrFg(modeColor, rc)
		}
	}

	styledTrailText, styledTapeText := "", ""
	if layout.TrailText != "" {
		styledTrailText = sgrFg(pal.FgMute, layout.TrailText)
	}
	if layout.TapeText != "" {
		styledTapeText = sgrFg(pal.FgMute, layout.TapeText)
	}

	var dockItemsStr strings.Builder
	itemNumber := 1

	type itemSpan struct {
		windowIndex, x0, x1 int
		cut                 string
	}
	var itemSpans []itemSpan
	var centerCustom, centerHelp []dockCustomHit
	relX := 0
	overflowX0, overflowX1 := 0, 0

	for _, name := range m.dockPlan.Center {
		if name != config.DockComponentWindows {
			cell := m.dockCustomCell(name)
			if cell == "" {
				continue
			}
			w := lipgloss.Width(cell)
			dockItemsStr.WriteString(cell)
			centerHelp = append(centerHelp, dockCustomHit{X0: relX, X1: relX + w, Name: name})
			if dockCellClickable(name) {
				centerCustom = append(centerCustom, dockCustomHit{X0: relX, X1: relX + w, Name: name})
			}
			relX += w
			continue
		}

		for _, dockItem := range layout.VisibleItems {
			windowIndex := dockItem.WindowIndex
			window := m.Windows[windowIndex]

			bgColor, fgColor := color.Color(pal.Panel), color.Color(pal.FgDim)
			emphasis := false

			isHighlighted := time.Now().Before(window.MinimizeHighlightUntil)

			switch {
			case isHighlighted:
				bgColor, emphasis = pal.Success, true
			case windowIndex == m.FocusedWindow:
				bgColor, emphasis = pal.Accent, true
			}
			if emphasis {
				fgColor = theme.ContrastText(bgColor)
			}

			nameLabel := sgrRun(sgrStyle{fg: fgColor, bg: bgColor, bold: emphasis}, dockItem.Label, "", 0, "")
			if st := dockItem.Status; st != "" && strings.HasSuffix(dockItem.Label, st+" ") {
				head := strings.TrimSuffix(dockItem.Label, st+" ")
				mark := theme.ReadableAt(agentGlyphColor(programAgentState(dockItem.State), pal), bgColor, theme.MarkFloor)
				nameLabel = sgrRun(sgrStyle{fg: fgColor, bg: bgColor, bold: emphasis}, head, "", 0, "") +
					sgrRun(sgrStyle{fg: mark, bg: bgColor, bold: true}, st, "", 0, "") +
					sgrRun(sgrStyle{fg: fgColor, bg: bgColor}, " ", "", 0, "")
			}

			if itemNumber > 1 {
				dockItemsStr.WriteString(" ")
				relX++
			}
			chunk := sgrFg(bgColor, m.Settings.GetDockPillLeftChar()) +
				nameLabel + sgrFg(bgColor, m.Settings.GetDockPillRightChar())
			dockItemsStr.WriteString(chunk)

			w := lipgloss.Width(chunk)
			span := itemSpan{windowIndex: windowIndex, x0: relX, x1: relX + w}
			if dockItem.Label != dockItem.labelAt(dockItem.Name) {
				span.cut = dockItem.Name
			}
			itemSpans = append(itemSpans, span)
			relX += w

			itemNumber++
		}

		if layout.TruncatedCount > 0 {
			marker := " ..."
			dockItemsStr.WriteString(coloredText(dockStripArrowFg(pal), marker))
			overflowX0, overflowX1 = relX, relX+lipgloss.Width(marker)
			relX = overflowX1
		}
	}

	m.dockCustomHits = m.dockCustomHits[:0]
	m.dockHelpHits = m.dockHelpHits[:0]
	dockY := m.GetDockbarContentYPosition()
	m.dockWorkspaceHits = m.dockWorkspaceHits[:0]
	m.dockWorkspaceArrowHits = m.dockWorkspaceArrowHits[:0]

	var leftB strings.Builder
	leftX := 0
	chip := m.spotlightChip()
	chipW := lipgloss.Width(chip)
	m.recordSpotlightChip(0, 0, dockY)
	calm := m.calmChip()
	calm += m.keyModeChip()
	if !m.dockPlan.Has(config.DockComponentMode) {
		if chip != "" {
			m.recordSpotlightChip(leftX, chipW, dockY)
		}
		leftB.WriteString(chip)
		leftB.WriteString(calm)
		leftX += chipW + lipgloss.Width(calm)
	}
	trailW := 0
	for _, name := range m.dockPlan.Left {
		var chunk string
		custom := false
		switch name {
		case config.DockComponentMode:
			chunk = styledModeText
			if chip != "" {
				m.recordSpotlightChip(leftX+lipgloss.Width(chunk), chipW, dockY)
				chunk += chip
			}
			chunk += calm
		case config.DockComponentWorkspaces:
			chunk = m.renderDockWorkspaceStrip(layout.WorkspaceStrip, leftX)
		case config.DockComponentTrail:
			chunk = styledTrailText
		case config.DockComponentTape:
			chunk = styledTapeText
		default:
			chunk, custom = m.dockCustomCell(name), dockCellClickable(name)
		}
		if chunk == "" {
			continue
		}
		w := lipgloss.Width(chunk)
		m.dockHelpHits = append(m.dockHelpHits,
			dockCustomHit{X0: leftX, X1: leftX + w, Y: dockY, Name: name})
		if custom {
			m.dockCustomHits = append(m.dockCustomHits,
				dockCustomHit{X0: leftX, X1: leftX + w, Y: dockY, Name: name})
		}
		leftB.WriteString(chunk)
		leftX += w
		if trailW = 0; name == config.DockComponentTrail {
			trailW = w
		}
	}
	leftInfo := leftB.String()

	renderWidth := m.GetRenderWidth()

	sessionStrip, sessionCells := m.buildDockSessionStrip()
	stripW := lipgloss.Width(sessionStrip)
	barWidth := max(renderWidth-stripW, 0)

	actualLeftWidth := lipgloss.Width(leftInfo)
	centerWidth := lipgloss.Width(dockItemsStr.String())
	anchored := centerWidth > 0 && layout.CustomCenter > 0
	centerX := actualLeftWidth
	if anchored {
		centerX = max(actualLeftWidth, min((renderWidth-centerWidth)/2, barWidth-centerWidth-layout.CenterRightReserve))
	}
	if centerWidth > 0 && !anchored {
		centerX += max(barWidth-actualLeftWidth-centerWidth-min(layout.RightWidth, max(barWidth-centerX-centerWidth, 0)), 0) / 2
	}
	rightRoom := max(barWidth-centerX-centerWidth, 0)
	rightWidth := min(layout.RightWidth, rightRoom)

	var rightInfo string
	var notifRule string

	var notif notifBlock
	var hasNotif bool
	centerShown := centerWidth
	if barWidth > actualLeftWidth {
		notif, hasNotif = m.dockNotificationBlock(barWidth, 0)
		if hasNotif && m.a11y != nil && len(notif.Choices) == 0 {
			hasNotif = false
		}
	}

	var rightCustom, rightHelp []dockCustomHit

	var buttons string
	if hasNotif && m.dockPlan.Has(config.DockComponentButtons) {
		buttons, rightCustom = m.dockButtonsBeside(rightRoom - dockNotifMinWidth)
	}
	if hasNotif {
		fixed := 0
		for _, h := range centerHelp {
			fixed = max(fixed, h.X1)
		}
		room := rightRoom - lipgloss.Width(buttons)
		want := min(notif.Width, notifReadableWidth) + 1
		for _, c := range notif.Choices {
			want = min(want+2+c.X1-c.X0, notif.Width+1)
		}
		cover := func(x int) {
			if room < want && x >= fixed && x < centerShown {
				room += centerShown - x
				centerShown = x
				if x == 0 {
					room += centerX - actualLeftWidth
					centerX = actualLeftWidth
				}
			}
		}
		if overflowX1 > overflowX0 {
			cover(overflowX0)
		}
		for i := len(itemSpans) - 1; i >= 0; i-- {
			x := itemSpans[i].x0
			if i > 0 {
				x--
			}
			cover(x)
		}
		if room < want && centerShown == 0 && trailW > 0 {
			room += trailW
			actualLeftWidth -= trailW
			centerX = actualLeftWidth
			leftInfo = cellstr.Cut(leftInfo, actualLeftWidth, "")
			m.dockHelpHits = m.dockHelpHits[:len(m.dockHelpHits)-1]
		}
		if notif, hasNotif = m.dockNotificationBlock(barWidth, room); room <= 0 {
			hasNotif = false
		}
	}
	dockItems := dockItemsStr.String()
	if centerShown < centerWidth {
		dockItems, centerWidth = cellstr.Cut(dockItems, centerShown, ""), centerShown
		itemSpans = sortx.DeleteFunc(itemSpans, func(s itemSpan) bool { return s.x1 > centerShown })
		if overflowX1 > centerShown {
			overflowX0, overflowX1 = 0, 0
		}
	}

	legend := m.dockModeLegend()
	if m.a11y != nil {
		legend = nil
	}
	switch {
	case hasNotif:
		m.notifDrawn = notif.drawn
		rightInfo = notif.Text
		notifRule = notif.Rule
		rightWidth = notif.Width
		if buttons != "" {
			for i := range rightCustom {
				rightCustom[i].X0 += notif.Width
				rightCustom[i].X1 += notif.Width
			}
			rightInfo += buttons
			rightWidth += lipgloss.Width(buttons)
		}
	case len(legend) > 0:
		rightInfo = renderModeLegend(legend, rightWidth, pal)
	default:
		rightInfo, rightCustom, rightHelp = m.renderDockRightCells(rightWidth, sysInfoStyle)
	}
	if w := lipgloss.Width(rightInfo); w > rightWidth {
		rightInfo = cellstr.Cut(rightInfo, rightWidth, "")
	}

	leftSpacer := max(centerX-actualLeftWidth, 0)
	rightSpacer := max(barWidth-centerX-centerWidth-rightWidth, 0)

	notifX0 := actualLeftWidth + leftSpacer + centerWidth + rightSpacer
	notifW := rightWidth - lipgloss.Width(buttons)
	m.notifHit = notifHitZones{
		Active:    hasNotif,
		X0:        notifX0,
		X1:        notifX0 + notifW,
		DismissX0: notifX0 + notifW - notif.DismissW,
		Y:         m.GetDockbarContentYPosition(),
		Cut:       hasNotif && notif.Cut,
	}
	if hasNotif {
		for _, c := range notif.Choices {
			m.notifHit.Choices = append(m.notifHit.Choices, notifSpan{X0: notifX0 + c.X0, X1: notifX0 + c.X1})
		}
	}
	if hasNotif && len(m.Notifications) > 0 {
		m.notifHit.Drawn = m.drawnCopy(m.Notifications[len(m.Notifications)-1])
		if notif.Cut {
			m.rememberMessage(m.notificationEntry(m.notifHit.Drawn))
		}
	}

	m.dockItemHits = m.dockItemHits[:0]
	itemsX, itemY := actualLeftWidth+leftSpacer, m.GetDockbarContentYPosition()
	for _, s := range itemSpans {
		m.dockItemHits = append(m.dockItemHits, dockItemHit{
			X0: itemsX + s.x0, X1: itemsX + s.x1, Y: itemY, WindowIndex: s.windowIndex, Cut: s.cut,
		})
	}
	for _, h := range centerCustom {
		m.dockCustomHits = append(m.dockCustomHits, dockCustomHit{
			X0: itemsX + h.X0, X1: itemsX + h.X1, Y: itemY, Name: h.Name,
		})
	}
	for _, h := range centerHelp {
		m.dockHelpHits = append(m.dockHelpHits, dockCustomHit{
			X0: itemsX + h.X0, X1: itemsX + h.X1, Y: itemY, Name: h.Name,
		})
	}
	rightBlockX := notifX0 + rightWidth - lipgloss.Width(rightInfo)
	for _, h := range rightCustom {
		m.dockCustomHits = append(m.dockCustomHits, dockCustomHit{
			X0: rightBlockX + h.X0, X1: rightBlockX + h.X1, Y: itemY, Name: h.Name, Button: h.Button,
		})
	}
	for _, h := range rightHelp {
		m.dockHelpHits = append(m.dockHelpHits, dockCustomHit{
			X0: rightBlockX + h.X0, X1: rightBlockX + h.X1, Y: itemY, Name: h.Name,
		})
	}

	m.dockOverflowHit = dockOverflowHit{}
	if overflowX1 > overflowX0 {
		m.dockOverflowHit = dockOverflowHit{
			Active: true, X0: itemsX + overflowX0, X1: itemsX + overflowX1,
			Y: itemY, Overflowed: layout.TruncatedCount,
		}
	}

	if m.paneHint != "" && !m.dockPlan.Has(config.DockComponentMode) && m.dockPlan.Has(config.DockComponentNotifications) && len(legend) == 0 {
		hint := m.dockTypingHint()
		if w := lipgloss.Width(hint) + 2; hint != "" && w <= rightSpacer {
			dockItems += coloredText(pal.FgDim, " "+hint+" ")
			centerWidth += w
			rightSpacer -= w
		}
	}
	dockBar, barW := assembleDockBar(leftInfo, actualLeftWidth, leftSpacer, dockItems, centerWidth,
		rightSpacer, rightInfo, rightWidth)

	if barW > barWidth {
		dockBar, barW = cellstr.Cut(dockBar, barWidth, ""), barWidth
	}

	m.dockSessionHits = m.dockSessionHits[:0]
	sessionX := barWidth + 1
	for _, c := range sessionCells {
		m.dockSessionHits = append(m.dockSessionHits, dockSessionHit{
			X0: sessionX, X1: sessionX + c.Width, Y: itemY, Action: c.Action,
		})
		sessionX += c.Width
	}
	dockBar += sessionStrip
	barW += stripW

	sepChar, ruleColor := m.Settings.GetWindowSeparatorChar(), m.railRule()
	if m.cachedSeparatorWidth != renderWidth || m.cachedSeparatorChar != sepChar || m.cachedSeparatorColor != ruleColor {
		m.cachedSeparator = lipgloss.NewStyle().
			Width(renderWidth).
			Foreground(ruleColor).
			Render(strings.Repeat(sepChar, renderWidth))
		m.cachedSeparatorWidth = renderWidth
		m.cachedSeparatorChar = sepChar
		m.cachedSeparatorColor = ruleColor
	}
	separator := m.cachedSeparator

	if ruleWidth := lipgloss.Width(notifRule); ruleWidth > 0 && notifX0 < renderWidth {
		if room := renderWidth - notifX0; ruleWidth > room {
			notifRule, ruleWidth = cellstr.Cut(notifRule, room, ""), room
		}
		separator = coloredText(ruleColor, strings.Repeat(sepChar, notifX0)) + notifRule +
			coloredText(ruleColor, strings.Repeat(sepChar, renderWidth-notifX0-ruleWidth))
	}

	if !m.Settings.DockCompact {
		if pad := renderWidth - barW; pad > 0 {
			dockBar += strings.Repeat(" ", pad)
		} else if pad < 0 {
			separator += strings.Repeat(" ", -pad)
		}
	}

	m.putDockHits()

	dockbarYPos := m.GetRenderHeight() - m.Settings.DockHeight()
	switch {
	case m.Settings.DockCompact:
		if m.Settings.DockbarPosition == "top" {
			dockbarYPos = 0
		}
		return dockBar, dockbarYPos
	case m.Settings.DockbarPosition == "top":
		return dockBar + "\n" + separator, 0
	}
	return separator + "\n" + dockBar, dockbarYPos
}

func assembleDockBar(left string, leftW, leftSpacer int, items string, itemsW, rightSpacer int, right string, rightW int) (string, int) {
	if strings.ContainsAny(left+items+right, "\t\n") {
		bar := lipgloss.JoinHorizontal(lipgloss.Top,
			left,
			lipgloss.NewStyle().Width(leftSpacer).Render(""),
			lipgloss.NewStyle().Render(items),
			lipgloss.NewStyle().Width(rightSpacer).Render(""),
			lipgloss.NewStyle().Width(rightW).Align(lipgloss.Right).Render(right),
		)
		return bar, lipgloss.Width(bar)
	}
	rightPad := max(rightW-lipgloss.Width(right), 0)
	var b strings.Builder
	b.Grow(len(left) + len(items) + len(right) + leftSpacer + rightSpacer + rightPad)
	b.WriteString(left)
	b.WriteString(strings.Repeat(" ", leftSpacer))
	b.WriteString(items)
	b.WriteString(strings.Repeat(" ", rightSpacer+rightPad))
	b.WriteString(right)
	return b.String(), leftW + leftSpacer + itemsW + rightSpacer + rightPad + lipgloss.Width(right)
}
