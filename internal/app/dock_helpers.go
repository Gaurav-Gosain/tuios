package app

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// DockItem represents a single item in the dock
type DockItem struct {
	WindowIndex int
	Label       string
	Width       int // Total width including circles
	// Number and Name are what the label was built from, so the layout can
	// rebuild it at a shorter length when the bar runs out of room.
	Number int
	Name   string
}

// DockLayout contains calculated layout information for the dock
type DockLayout struct {
	// ModeLabel is the mode pill's text without its caps; the renderer decides
	// whether it wears any. TrailText is the workspace readout and TapeText the
	// project-tape badge, both styled as passive information. They are separate
	// because they are separate components now: the badge used to be glued onto
	// the readout, so neither could be moved or dropped without the other.
	ModeLabel  string
	TrailText  string
	TapeText   string
	LeftWidth  int
	RightWidth int
	// CenterRightReserve is the room a custom center keeps on its right: the
	// right block's resting width, and at least a notification's mark and
	// opening gap, so a message never resizes or moves the center.
	CenterRightReserve int
	// CustomLeft, CustomCenter and CustomRight are the room the custom cells on each side asked for, so the
	// layout pass and the draw pass reserve against the same number.
	CustomLeft     int
	CustomCenter   int
	CustomRight    int
	TruncatedCount int        // Number of items that don't fit
	VisibleItems   []DockItem // Items that fit and should be displayed
	ModeInfo       ModeInfo   // Mode display information for styling
	WorkspaceStrip dockWorkspaceStrip
}

// dockWorkspaceTab is one workspace chip in the dock's clickable strip.
//
// Label and Width travel together on purpose. A chip used to be a digit, so its
// width was a function of its number and the renderer and the hit-testing could
// each derive it. A named workspace makes the width a function of the label, and
// two places deriving the same width from state that has since moved is exactly
// how a minimized dock entry came to be unclickable while the cell to its right
// worked. Both are computed once, here, and everything downstream reads them.
type dockWorkspaceTab struct {
	Workspace int
	Label     string
	Active    bool
	// Dragged is the pill the pointer has picked up. The strip lifts it onto the
	// hover ground for as long as the gesture runs, because a reorder with no
	// mark on the thing being reordered leaves the user watching pills swap with
	// no way to tell which one they are holding.
	Dragged bool
	Width   int
	// Gap is the width of what is drawn in front of this tab when another tab
	// precedes it: the bare column between pills, or the [dock.tabs] separator
	// between flat tabs.
	Gap int
	// Add marks the trailing "+" tab, which opens the next free workspace rather
	// than switching to an existing one.
	Add bool
	// Attention is a workspace with a pane that waits for a person, drawn in
	// [dock.tabs] attention_fg when it is set.
	Attention bool
}

// dockWorkspaceHit is where a tab was drawn on the last frame. Recorded by the
// renderer rather than recomputed by the mouse handler so the two dock paths
// (compositor layer and fullscreen fast path) can never disagree about it.
type dockWorkspaceHit struct {
	X0, X1, Y, Workspace int
}

// dockWorkspaceArrowHit is where an overflow arrow was drawn, and which way it
// steps the strip. Recorded alongside the pills for the same reason: the
// gutters exist only while the strip overflows, so their columns are a fact
// about the frame rather than something a handler can work out.
type dockWorkspaceArrowHit struct {
	X0, X1, Y, Delta int
}

// dockItemHit is where a minimized entry was drawn on the last frame, recorded
// for the same reason its neighbouring workspace tab is. The entries are
// centred against the room the left and right regions leave, so recomputing
// their columns means recomputing the whole bar and getting the same answer
// from state that has moved on since the frame was painted. The mode pill and
// the stats readout both change width on their own, which walked the clickable
// region off the entry the user could see.
type dockItemHit struct {
	X0, X1, Y, WindowIndex int
}

// dockOverflowHit is where the entries' overflow marker was drawn, and whether
// there was one. The marker stands for the panes the bar had no room for, and
// with no rectangle of its own it was the only object on the dock that could be
// seen and not clicked. It opens go-to on this session's panes, which lists them all.
type dockOverflowHit struct {
	Active     bool
	X0, X1, Y  int
	Overflowed int
}

// dockWorkspacePillGap is the bare column between two pills. The pills carry a
// fill of their own, so the gap is what makes them read as separate things
// rather than as one banded run, and it belongs to neither pill's hit rect.
const dockWorkspacePillGap = 1

// dockWorkspaceArrowWidth is one overflow gutter: the arrow and the column
// separating it from the pills. Both gutters are held open for as long as the
// strip scrolls at all, so reaching an end does not reflow the pills under the
// pointer that just clicked.
const dockWorkspaceArrowWidth = 2

// workspacePillWidth is the column span of a pill carrying the given label: the
// label, a column of padding either side of it, and the caps. The span follows
// the label and nothing else, so a named workspace and a numbered one are
// measured by the same rule.
//
// The caps are counted here and nowhere else, which is what puts them inside
// the rectangle the renderer records: a cap is part of the pill's shape, so
// clicking the rounded end selects the workspace it belongs to.
func workspacePillWidth(label string, s *config.Settings) int {
	lc, rc := s.GetDockWorkspaceCapLeft(), s.GetDockWorkspaceCapRight()
	return lipgloss.Width(lc) + lipgloss.Width(rc) + lipgloss.Width(label) + 2
}

// dockTabs is the [dock.tabs] table, or its zero value when there is no config.
// It copies the table, so a pass over the strip reads it once and hands the
// result down rather than asking again per tab.
func (m *OS) dockTabs() config.DockTabsConfig {
	if m.UserConfig == nil {
		return config.DockTabsConfig{}
	}
	return m.UserConfig.Dock.Tabs
}

// dockTabWidth is the column span of a tab carrying label: a pill's (see
// workspacePillWidth), or a flat tab's label and its column of padding either
// side. A flat tab with caps is as wide as a pill.
func (m *OS) dockTabWidth(t *config.DockTabsConfig, label string) int {
	if t.Flat() && !t.Caps {
		return lipgloss.Width(label) + 2
	}
	return workspacePillWidth(label, &m.Settings)
}

// dockTabGap is the width drawn between two tabs.
func dockTabGap(t *config.DockTabsConfig) int {
	if t.Flat() && t.Separator != "" {
		return lipgloss.Width(t.Separator)
	}
	return dockWorkspacePillGap
}

// workspaceTabText is workspace n's label through the tab format, before the
// label cap. {zoom} is only ever filled on the current workspace, the one whose
// zoom state the session tracks.
func (m *OS) workspaceTabText(tabs *config.DockTabsConfig, n int) string {
	zoom := ""
	if n == m.dockWorkspace() && tabs.ZoomMarker != "" && m.zoomedWindow() != nil {
		zoom = tabs.ZoomMarker
	}
	// An unnamed workspace passes no name, so the format can leave {name}
	// out rather than repeat the number {index} already shows. The title is
	// worked out only for a format that shows it.
	title := ""
	if strings.Contains(m.Settings.DockWorkspaceTabFormat, "{title}") {
		title = m.workspaceTabTitle(n)
	}
	return m.Settings.FormatWorkspaceTab(printableTitle(m.workspaceGivenName(n)), title, n, tabs.Icon(n), zoom)
}

// workspaceTabTitle is what {title} shows on workspace n's tab: the title of
// the pane that speaks for it (workspaceActivePane), as that pane's title bar
// names it, through appearance.window_title_format. Empty when no pane speaks
// for it or the pane shows no title.
//
// A pane this client does not watch kept the title its emulator last saw, so
// its title comes from the daemon's listing, which reads every pane. That is
// the case for every pane of a workspace out of view, which is most tabs.
func (m *OS) workspaceTabTitle(n int) string {
	w := m.workspaceActivePane(n)
	if w == nil {
		return ""
	}
	name := paneName(w, &m.Settings)
	if m.windowUnwatched(w) {
		if t := m.daemonWindowTitle(w.ID); t != "" && !isDefaultTitle(t, w.ID) {
			name = printableTitle(t)
		}
	}
	if name == "" && m.Settings.WindowTitleFormat == "" {
		return ""
	}
	return strings.TrimSpace(m.Settings.FormatWindowTitle(name, m.workspacePosition(w), w.CWD()))
}

// dockTabsReadListing reports whether the dock's tabs read the daemon's
// listing: the tab format shows {title} and the dock is on screen. The
// listing is then kept fresh on the daemon's push, as it is for an open rail,
// so a tab follows a pane out of view.
func (m *OS) dockTabsReadListing() bool {
	return m.Settings.DockbarPosition != "hidden" &&
		strings.Contains(m.Settings.DockWorkspaceTabFormat, "{title}")
}

// daemonWindowTitle is the title the daemon's listing holds for window id of
// the attached session, or empty when the listing does not have it.
func (m *OS) daemonWindowTitle(id string) string {
	if m.DaemonClient == nil {
		return ""
	}
	for _, s := range m.DaemonClient.SessionWindows(m.SessionName) {
		if s.ID == id {
			return s.Title
		}
	}
	return ""
}

// workspacePillName is the whole name a pill stands for: the workspace's
// label (WorkspaceLabel), laundered as chrome and uncapped. This is
// what the hover label says, so the words come from state at draw time and a
// rename is on the label the same frame it lands.
func (m *OS) workspacePillName(n int) string {
	label := printableTitle(m.WorkspaceLabel(n))
	if label == "" {
		label = strconv.Itoa(m.workspaceDisplayNumber(n))
	}
	return label
}

// workspacePillLabel is what a pill prints: the name through the configured
// tab format, capped by appearance.dock_workspace_label_max. A cap of 0 draws
// the whole name; the strip's scroll arithmetic is what handles a bar that no
// longer fits it.
func (m *OS) workspacePillLabel(n int) string {
	tabs := m.dockTabs()
	return m.workspacePillLabelWith(&tabs, n)
}

// workspacePillLabelWith is workspacePillLabel for a caller that has already
// read [dock.tabs].
func (m *OS) workspacePillLabelWith(tabs *config.DockTabsConfig, n int) string {
	label := m.workspaceTabText(tabs, n)
	if limit := m.Settings.DockWorkspaceLabelMax; limit > 0 {
		label = overlay.Truncate(label, limit)
	}
	// The marks ride after the cap, so a long name never cuts them.
	if mark := m.workspaceMarks(tabs, n); mark != "" {
		label += mark
	}
	return label
}

// workspacePillClipped reports whether the pill had to cut its label short,
// which is the only case with anything left to reveal. The label is measured
// through the tab format, because that is what the pill draws: a short name can
// still be clipped once the format lengthens it.
func (m *OS) workspacePillClipped(n int) bool {
	limit := m.Settings.DockWorkspaceLabelMax
	if limit <= 0 {
		return false
	}
	tabs := m.dockTabs()
	return lipgloss.Width(m.workspaceTabText(&tabs, n)) > limit
}

// workspacePillHidesName reports whether the pill does not show workspace n's
// whole name, which is when the hover label has something to say: the pill cut
// the name short, or the tab format has no {name}. An unnamed workspace's name
// is its number, so it has nothing to add when the format shows {index}. A
// format with neither, such as "{icon}", shows no number at all, so the label
// gives it.
func (m *OS) workspacePillHidesName(n int) bool {
	if m.workspacePillClipped(n) {
		return true
	}
	format := m.Settings.DockWorkspaceTabFormat
	if format == "" || strings.Contains(format, "{name}") {
		return false
	}
	return m.workspacePillName(n) != strconv.Itoa(m.workspaceDisplayNumber(n)) || !strings.Contains(format, "{index}")
}

// occupiedWorkspaceNumbers lists the workspaces worth showing: those holding a
// window, plus the current one even when it is empty. It answers which, in
// numeric order, and occupiedWorkspaces answers where.
func (m *OS) occupiedWorkspaceNumbers() []int {
	ws := make([]int, 0, m.NumWorkspaces)
	for i := 1; i <= m.NumWorkspaces; i++ {
		if i == m.dockWorkspace() || m.GetWorkspaceWindowCount(i) > 0 {
			ws = append(ws, i)
		}
	}
	return ws
}

// occupiedWorkspaces lists the workspaces worth showing, arranged the way the
// session shows them. Shared by the dock strip and the rail band so the two name
// the same set in the same order.
func (m *OS) occupiedWorkspaces() []int {
	return m.workspaceDisplayOrder(m.occupiedWorkspaceNumbers())
}

// buildDockWorkspaceTabs returns the dock's workspace strip: every occupied
// workspace plus the current one, in order. Fewer than two means there is
// nowhere a click could take you, so the strip stays off and the idle dock is
// exactly what it was.
func (m *OS) buildDockWorkspaceTabs() []dockWorkspaceTab {
	if !m.Settings.DockWorkspaceTabs {
		return nil
	}
	style := m.dockTabs()
	tabs := make([]dockWorkspaceTab, 0, m.NumWorkspaces)
	gap := dockTabGap(&style)
	for _, n := range m.occupiedWorkspaces() {
		label := m.workspacePillLabelWith(&style, n)
		tabs = append(tabs, dockWorkspaceTab{
			Workspace: n,
			Label:     label,
			Active:    n == m.dockWorkspace(),
			Dragged:   m.dockWorkspaceDrag.Dragging && n == m.dockWorkspaceDrag.Workspace,
			Width:     m.dockTabWidth(&style, label),
			Gap:       gap,
			Attention: style.AttentionFg != "" && n != m.dockWorkspace() && m.workspaceWantsAttention(n),
		})
	}
	// A trailing "+" opens the next empty workspace, so making one is a click
	// rather than a remembered keybind. With it appended even a single-workspace
	// session has two tabs, which is what makes the strip worth showing at all.
	// Flat tabs are a status line rather than a control strip: they drop the
	// "+" unless asked for it, and show even a lone workspace.
	flat := style.Flat()
	if next := m.nextFreeWorkspace(); next > 0 && (!flat || style.ShowAdd) {
		tabs = append(tabs, dockWorkspaceTab{Add: true, Label: "+", Width: m.dockTabWidth(&style, "+"), Gap: gap})
	}
	if len(tabs) < 2 && (!flat || len(tabs) == 0) {
		return nil
	}
	return tabs
}

// nextFreeWorkspace is the lowest-numbered workspace holding no windows, or 0
// when every one is in use.
func (m *OS) nextFreeWorkspace() int {
	for i := 1; i <= m.NumWorkspaces; i++ {
		if i != m.dockWorkspace() && m.GetWorkspaceWindowCount(i) == 0 {
			return i
		}
	}
	return 0
}

// dockWorkspaceTabsWidth is the width every tab would take laid out at once,
// including the gaps between them and the column separating the strip from the
// mode pill. Zero when the strip is off. This is what the strip wants; what it
// gets is the budget planDockWorkspaceStrip is handed.
func dockWorkspaceTabsWidth(tabs []dockWorkspaceTab) int {
	if len(tabs) == 0 {
		return 0
	}
	w := 1
	for i, t := range tabs {
		if i > 0 {
			w += t.Gap
		}
		w += t.Width
	}
	return w
}

// dockWorkspaceStrip is the strip as this frame will draw it: the run of pills
// that fits, whether there is more workspace either side of that run, and the
// pinned "+".
//
// The "+" is held out of the scrolling run on purpose. It is not a workspace,
// it is the control that makes one, and a scrolled-away "+" would leave the
// only way to add a workspace behind an arrow the user has no reason to press.
type dockWorkspaceStrip struct {
	Pills     []dockWorkspaceTab
	Add       *dockWorkspaceTab
	MoreLeft  bool
	MoreRight bool
	// Scrolls is set once the pills stopped fitting: both arrow gutters are then
	// held open and Inner is the fixed span the pills are drawn into, so the
	// "+" and the readout behind it do not walk about as the strip scrolls.
	Scrolls bool
	Inner   int
	Width   int
}

// pillsSpan is the width of tabs[from:to) laid out with their gaps.
func pillsSpan(tabs []dockWorkspaceTab, from, to int) int {
	w := 0
	for i := from; i < to; i++ {
		if i > from {
			w += tabs[i].Gap
		}
		w += tabs[i].Width
	}
	return w
}

// pillsFitting is how many whole pills from first fit in width cells. Zero is a
// real answer: a pill drawn past the viewport it was measured into would push
// the "+" onto columns the bar's own truncation then takes away, leaving a
// recorded rectangle over cells nobody can see.
func pillsFitting(tabs []dockWorkspaceTab, first, width int) int {
	n := 0
	for i := first; i < len(tabs); i++ {
		if pillsSpan(tabs, first, i+1) > width {
			break
		}
		n++
	}
	return n
}

// planDockWorkspaceStrip decides what the strip draws in the room the mode pill
// and the readout leave it, and records the scroll offset it settled on.
//
// The offset is only ever pulled back to the current workspace when that
// workspace has changed since the last frame. A switch by keyboard therefore
// scrolls the strip to the pill it just made active, while a user reading along
// the strip with the arrows keeps the run they scrolled to.
func (m *OS) planDockWorkspaceStrip(room, barWidth int) dockWorkspaceStrip {
	m.ensureDockPlan()
	if !m.dockPlan.Has(config.DockComponentWorkspaces) {
		return dockWorkspaceStrip{}
	}
	tabs := m.buildDockWorkspaceTabs()
	if len(tabs) == 0 {
		return dockWorkspaceStrip{}
	}

	// The strip takes the columns it asks for while that is at most two thirds
	// of the bar. Past that it is held to half and scrolls: a session of named
	// workspaces would otherwise leave the minimized entries and the meters
	// nothing, and reading the strip with an arrow costs a click where a
	// minimized pane with no entry costs a search.
	budget := min(dockWorkspaceTabsWidth(tabs), room)
	if budget > barWidth*2/3 {
		budget = min(barWidth/2, room)
	}

	strip := dockWorkspaceStrip{Pills: tabs}
	if last := tabs[len(tabs)-1]; last.Add {
		strip.Add = &last
		strip.Pills = tabs[:len(tabs)-1]
	}

	// The leading column and the "+" are spent before the pills get a look, so a
	// dock too narrow for the workspaces still carries the control that makes
	// one.
	addSpan := 0
	if strip.Add != nil {
		addSpan = strip.Add.Gap + strip.Add.Width
	}
	avail := budget - 1 - addSpan
	if avail <= 0 || len(strip.Pills) == 0 {
		return m.addOnlyStrip(strip, budget)
	}

	if natural := pillsSpan(strip.Pills, 0, len(strip.Pills)); natural <= avail {
		m.dockWorkspaceScroll, m.dockWorkspaceScrollFor, m.dockWorkspaceScrollAt = 0, m.dockWorkspace(), 0
		strip.Width = 1 + natural + addSpan
		return strip
	}

	inner := avail - 2*dockWorkspaceArrowWidth
	if inner < 1 {
		// Room for the gutters and nothing to put between them: the arrows would
		// scroll a strip with no pills in it.
		return m.addOnlyStrip(strip, budget)
	}
	strip.Scrolls, strip.Inner = true, inner

	all := strip.Pills
	first := m.dockWorkspaceScroll
	// A switch pulls the strip to the workspace it made current, and so does a
	// resize: a viewport that just narrowed can leave the current pill outside a
	// run the user never scrolled. Scrolling by arrow changes neither, so it
	// keeps the run it was given.
	if m.dockWorkspace() != m.dockWorkspaceScrollFor || inner != m.dockWorkspaceScrollAt {
		m.dockWorkspaceScrollFor, m.dockWorkspaceScrollAt = m.dockWorkspace(), inner
		first = scrollToShow(all, m.activePillIndex(all), first, inner)
	}
	first = min(max(first, 0), lastScrollOffset(all, inner))
	m.dockWorkspaceScroll = first

	count := pillsFitting(all, first, inner)
	if count == 0 {
		// Not even the narrowest pill fits between the gutters — an uncapped
		// label on a narrow bar is how. Arrows over an empty track scroll
		// nothing, so the strip falls back to the "+" and the current pill cut
		// to whatever the viewport holds: a strip with no pill leaves the
		// workspaces nothing to see or click.
		return m.pinCurrentPill(strip, inner, addSpan, budget)
	}
	strip.Pills = all[first : first+count]
	strip.MoreLeft = first > 0
	strip.MoreRight = first+count < len(all)
	strip.Width = 1 + 2*dockWorkspaceArrowWidth + inner + addSpan
	return strip
}

// addOnlyStrip is what a strip with no room for a pill draws: the "+" against
// the leading column, and nothing if there is not even room for that. The gap
// between pills goes with the pills.
func (m *OS) addOnlyStrip(strip dockWorkspaceStrip, budget int) dockWorkspaceStrip {
	strip.Pills, strip.Scrolls, strip.Width = nil, false, 0
	switch {
	case strip.Add == nil:
	case budget >= 1+strip.Add.Width:
		strip.Width = 1 + strip.Add.Width
	default:
		strip.Add = nil
	}
	return strip
}

// pinCurrentPill draws the current workspace's pill alone, cut to the room a
// scrolling viewport would have had. It is the fallback for a strip whose
// every pill is wider than that room. The geometry is the scrolled strip's:
// the gutters hold their columns and the "\+" stays pinned at the end, so a
// dock that narrows further degrades the same way it already does.
func (m *OS) pinCurrentPill(strip dockWorkspaceStrip, inner, addSpan, budget int) dockWorkspaceStrip {
	style := m.dockTabs()
	labelBudget := inner - m.dockTabWidth(&style, "")
	if labelBudget < 1 || len(strip.Pills) == 0 {
		return m.addOnlyStrip(strip, budget)
	}
	active := m.activePillIndex(strip.Pills)
	pill := strip.Pills[active]
	pill.Label = overlay.Truncate(pill.Label, labelBudget)
	pill.Width = m.dockTabWidth(&style, pill.Label)
	strip.Pills = []dockWorkspaceTab{pill}
	strip.MoreLeft, strip.MoreRight = false, false
	strip.Width = 1 + 2*dockWorkspaceArrowWidth + inner + addSpan
	return strip
}

// activePillIndex is where the current workspace sits in the strip, or 0 when
// it is not in it.
func (m *OS) activePillIndex(pills []dockWorkspaceTab) int {
	for i, p := range pills {
		if p.Active {
			return i
		}
	}
	return 0
}

// scrollToShow is the smallest move from first that brings pill active into the
// viewport, scrolling back for a pill off the left end and forward for one off
// the right.
func scrollToShow(pills []dockWorkspaceTab, active, first, inner int) int {
	if active < first {
		return active
	}
	for first < active && first+pillsFitting(pills, first, inner) <= active {
		first++
	}
	return first
}

// lastScrollOffset is the furthest the strip can scroll: the first offset whose
// run reaches the final pill. Scrolling past it would open dead columns at the
// right-hand end.
func lastScrollOffset(pills []dockWorkspaceTab, inner int) int {
	for i := range pills {
		if pillsSpan(pills, i, len(pills)) <= inner {
			return i
		}
	}
	return max(len(pills)-1, 0)
}

// DockWorkspacePillAt returns the workspace of the pill covering the absolute
// cell (x, y), or 0. Unlike DockWorkspaceAt it does not resolve the trailing "+"
// tab: that tab stands for a workspace that does not exist yet, and there is
// nothing there to rename.
func (m *OS) DockWorkspacePillAt(x, y int) int {
	for _, h := range m.dockWorkspaceHits {
		if y == h.Y && x >= h.X0 && x < h.X1 {
			return h.Workspace
		}
	}
	return 0
}

// DockWorkspaceAt returns the workspace whose dock tab covers the absolute cell
// (x, y), or 0 when none does.
func (m *OS) DockWorkspaceAt(x, y int) int {
	for _, h := range m.dockWorkspaceHits {
		if y == h.Y && x >= h.X0 && x < h.X1 {
			if h.Workspace == 0 {
				// The "+" tab: resolve it now so a click lands on a real
				// workspace even if the strip was drawn a frame ago.
				return m.nextFreeWorkspace()
			}
			return h.Workspace
		}
	}
	return 0
}

// ScrollDockWorkspacesAt steps the strip when (x, y) is on one of its overflow
// arrows, and reports whether it was.
//
// A click steps one pill. The pills are as wide as the names on them, so a page
// is a different distance every time and would skip past the workspace the user
// was reaching for; one pill per click is the same gesture the arrows on a tab
// strip have anywhere else.
func (m *OS) ScrollDockWorkspacesAt(x, y int) bool {
	for _, h := range m.dockWorkspaceArrowHits {
		if y == h.Y && x >= h.X0 && x < h.X1 {
			// The upper bound belongs to the next layout pass, which knows how
			// many pills fit; here only the floor is knowable.
			m.dockWorkspaceScroll = max(m.dockWorkspaceScroll+h.Delta, 0)
			return true
		}
	}
	return false
}

// CalculateDockLayout calculates the layout for the dock including positions of all items.
// This function is shared between rendering (render.go) and mouse handling (mouse.go)
// to ensure consistent positioning.
func (m *OS) CalculateDockLayout() DockLayout {
	m.ensureDockPlan()
	layout := DockLayout{}

	// Build left side text (compact format)
	layout.ModeLabel, layout.TrailText, layout.TapeText, layout.LeftWidth, layout.ModeInfo = m.buildDockLeftText()

	// The custom cells on each side are measured once, here, and the draw pass
	// reads the same numbers. This is the single-source-of-truth the plan/draw
	// divergence in this file has cost bugs for.
	layout.CustomLeft = m.dockCustomWidth(m.dockPlan.Left)
	layout.CustomCenter = m.dockCustomWidth(m.dockPlan.Center)
	layout.CustomRight = m.dockCustomWidth(m.dockPlan.Right)
	layout.LeftWidth += layout.CustomLeft

	// The session controls hold the bar's right-hand end and never give any of it
	// up, so everything else is laid out against what they leave rather than
	// against the screen.
	barWidth := max(m.GetRenderWidth()-m.dockSessionStripWidth(), 0)

	// The workspace strip rides in the left region, so the dock items are laid
	// out against the room it leaves.
	layout.WorkspaceStrip = m.planDockWorkspaceStrip(max(barWidth-layout.LeftWidth, 0), barWidth)
	layout.LeftWidth += layout.WorkspaceStrip.Width

	// Get all dock items
	allItems := m.getDockItems()

	// Calculate right side width. The estimate below is what the right block
	// would like; on a narrow screen it is capped at what the left block leaves,
	// otherwise the two together are wider than the dock and the right-hand end
	// (the system stats, or the copy-mode help) is drawn off the screen.
	//
	// The minimized entries are measured out of that room first. A meter is a
	// readout the user cannot act on; a minimized entry is the only way back to
	// a pane by mouse, and when it was dropped it degraded to a "..." that
	// carried no hit rectangle at all. So the readouts yield their columns
	// before the entries do. A live message is exempt: it is an event that just
	// happened, not metering, and it already holds the block for its duration.
	//
	// The entries degrade in steps before the readouts lose anything: full
	// names, then names sharing the bar, then the readouts' columns, then the
	// entries themselves.
	room := max(barWidth-layout.LeftWidth, 0)
	want, yields := m.dockRightWidth()
	if layout.CustomCenter > 0 {
		// A popup must not resize the centered group by shortening its panes.
		// Reserve custom cells first; the renderer fits the right block beside it.
		// The reserve is what the right block holds with no message up (the
		// meters and the right-hand custom cells), so a crowded bar clamps the
		// center left of them instead of cutting them.
		persistent := want
		if !yields {
			persistent = m.calculateDockRightWidth()
		}
		if m.dockPlan.Has(config.DockComponentNotifications) {
			persistent = max(persistent, notifChromeWidth+1)
		}
		layout.CenterRightReserve = min(persistent, room)
		items := layout
		items.LeftWidth += layout.CustomCenter
		items.RightWidth = layout.CenterRightReserve
		items.calculateItemPositions(barWidth, allItems)
		layout.VisibleItems, layout.TruncatedCount = items.VisibleItems, items.TruncatedCount
		layout.RightWidth = min(want, room)
		return layout
	}
	if yields {
		if dockItemsWidth(allItems) > max(room-want, 0) &&
			!shortenDockItemNames(max(room-want, 0), allItems) {
			// The button row keeps its more button, so every button stays
			// one click away.
			want = m.dockButtonsWidth(dockButtonsFit{compact: true})
		}
		room = max(room-dockItemsWidth(allItems), 0)
	}
	// With a live message, the right block keeps its full width, and the
	// position pass shortens the entries' names into what the block leaves.
	layout.RightWidth = min(want, room)

	// Calculate how many items fit and their positions
	layout.calculateItemPositions(barWidth, allItems)

	return layout
}

// ModeInfo contains mode display information
type ModeInfo struct {
	Block     string      // The character to display (e.g., "█")
	Color     color.Color // The pill's fill: a slot at 16 colours, so its ink is picked by slot
	CursorPos string      // Cursor position for copy mode (empty otherwise)
	IsTiling  bool        // Whether tiling mode is active
	NextSplit string      // Next split direction when tiling ("V" or "H")
}

// prefixArmed reports whether the leader, or one of its menus, waits for a key.
func (m *OS) prefixArmed() bool {
	return m.PrefixActive || m.SubMenu != SubMenuNone || m.Menu != ""
}

// tiledModeLabel is the mode pill's label in terminal or window mode. With
// tiling off it is the mode's own icon. With tiling on it is the tiling icon
// and the next split, unless appearance.dock_mode_pill is "input": then the
// mode's own icon keeps its place and the split letter alone says tiling is
// on, so the two modes differ by more than colour (discussion 1182).
//
// The built-in icons carry their own padding. A configured one such as "TL"
// does not, and the letter used to run into it ("TLV"), so a space goes
// between them when the icon does not end in one.
func (m *OS) tiledModeLabel(modeIcon, nextSplit string) string {
	if !m.AutoTiling {
		return modeIcon
	}
	icon := m.Settings.GetDockModeIconTiling()
	if m.Settings.DockModePill == "input" {
		icon = modeIcon
	}
	if nextSplit != "" && icon != "" && !strings.HasSuffix(icon, " ") {
		icon += " "
	}
	return icon + nextSplit
}

// prefixOnPill reports whether the dock's mode pill shows the armed leader.
// The floating badge takes over when the dock is hidden, when the plan has
// no mode pill, or when appearance.dock_prefix_indicator is "badge".
func (m *OS) prefixOnPill() bool {
	return m.prefixArmed() && m.prefixPillShown()
}

// prefixPillShown reports whether an armed leader would go on the pill.
func (m *OS) prefixPillShown() bool {
	if m.Settings.DockPrefixIndicator == "badge" || m.Settings.DockbarPosition == "hidden" {
		return false
	}
	m.ensureDockPlan()
	return m.dockPlan.Has(config.DockComponentMode)
}

// withLockIcon puts the lock state after a mode pill's label.
func withLockIcon(label, icon string) string {
	return strings.TrimRight(label, " ") + " " + icon
}

// buildDockLeftText builds the dock's left region: the mode pill's label, the
// passive badges trailing it, the width the two claim, and the mode info the
// renderer styles them with.
func (m *OS) buildDockLeftText() (modeLabel, trail, tape string, width int, modeInfo ModeInfo) {
	m.ensureDockPlan()
	focusedWindow := m.GetFocusedWindow()

	// Build mode info (will be styled with colors in render.go)
	modeInfo = ModeInfo{
		Block:    "█",
		IsTiling: m.AutoTiling,
	}

	// Get next split direction if tiling is active and the pill shows it.
	if m.AutoTiling && m.Settings.DockModeSplitLetter {
		modeInfo.NextSplit = m.nextSplitIndicator(focusedWindow)
	}

	switch {
	case m.prefixOnPill():
		// The leader is armed and waits for a key. The pill says so in the
		// warning colour, where the eye already looks for the mode, in place
		// of the floating badge. It comes first: the leader works from the rail
		// too. See renderOverlays.
		modeInfo.Color = theme.UI().Warning
		modeLabel = m.Settings.GetDockModeIconPrefix()
		// Lock mode says it is unlocked while the leader waits. See
		// lock_mode.go.
		if m.lockPillShown() {
			modeLabel = withLockIcon(modeLabel, m.Settings.GetDockLockIcon(false))
		}
	case m.Nested() && (focusedWindow == nil || !focusedWindow.CopyModeVisible()):
		// Nest mode: tuios is off for this client. The pill says so in the
		// info colour, which no other mode wears, and names the one key that
		// turns it back on. Copy mode has the keys while it is up, and its
		// pill says so instead. See nest_mode.go.
		modeInfo.Color = theme.UI().Info
		modeLabel = m.nestLabel()
	case m.SidebarFocused:
		// The rail owns the keyboard: the mode pill is the authoritative "who has
		// input" indicator, so it says so in accent, outranking the pane mode.
		modeInfo.Color = theme.UI().Accent
		modeLabel = "SIDEBAR"
	case m.HoldModeActive():
		// A momentary mode has to read differently from the mode it borrows.
		// Window mode entered by holding a key ends the moment the key is let
		// go, and the pill is the only place that says so.
		modeInfo.Color = theme.DockColorWindow()
		modeLabel = m.Settings.GetDockModeIconWindow() + " HOLD"
	case m.hints != nil:
		// Hints mode owns the keyboard, so the pill names it. The legend at
		// the dock's other end says what its keys do.
		modeInfo.Color = theme.DockColorCopy()
		modeLabel = "HINTS"
	case focusedWindow != nil && m.MultiCopy.Has(focusedWindow.ID):
		// Multi copy mode is held from either mode, so it names itself in
		// both: how many panes it drives, and after a search how many matched.
		modeInfo.Color = theme.DockColorMultifocus()
		modeLabel, _ = m.multiCopyPill()
	case m.Mode == TerminalMode:
		if focusedWindow.CopyModeVisible() {
			// Copy mode
			modeInfo.Color = theme.DockColorCopy()
			modeInfo.CursorPos = fmt.Sprintf("%d:%d", focusedWindow.CopyMode.CursorY, focusedWindow.CopyMode.CursorX)
			modeLabel = " " + modeInfo.CursorPos + " "

		} else {
			// Terminal mode
			modeInfo.Color = theme.DockColorTerminal()
			modeLabel = m.tiledModeLabel(m.Settings.GetDockModeIconTerminal(), modeInfo.NextSplit)
			// Lock mode says every key but the leader goes to the pane.
			if m.Locked() {
				modeLabel = withLockIcon(modeLabel, m.Settings.GetDockLockIcon(true))
			}
		}
	default:
		// Window mode
		modeInfo.Color = theme.DockColorWindow()
		modeLabel = m.tiledModeLabel(m.Settings.GetDockModeIconWindow(), modeInfo.NextSplit)
	}

	// Add zoom indicator. The workspace's zoomed pane, not the focused one: the
	// pane filling the box may be one a peer zoomed, and the chip is meant to
	// say why the other panes are not on screen. See zoomedWindow.
	if m.zoomedWindow() != nil && !m.SidebarFocused {
		modeLabel += " Z"
	}

	// The chip is a filled pill, so its background has to end the way it
	// starts. The icons above carry their own padding, and every suffix (the
	// split direction, the zoom flag) landed after the trailing space, leaving
	// the fill flush against the last glyph; the rail's label had none at all.
	// One cell either side, applied once, whatever the label ended up being.
	//
	// A label with nothing in it draws no pill at all: a person who set the
	// mode's icon to the empty string asked for no icon, and an empty filled
	// pill with caps would be an icon of its own.
	if trimmed := strings.TrimSpace(modeLabel); trimmed != "" {
		modeLabel = " " + trimmed + " "
	} else {
		modeLabel = ""
	}

	// What is left of the "2:3 • 5  3 " stats blob. The totals went: the strip
	// two cells to the right names every occupied workspace and marks the
	// current one, so "5 terminals across 3 workspaces" drove no decision and
	// cost two icons and a separator to say.
	//
	// The "<workspace>:<windows here>" readout stays, quiet and unbolded. It is
	// the one number the strip does not carry, and it is the dock's live count
	// of the current workspace, which the e2e harness reads as its source of
	// truth for how many panes exist. Cutting it too is a separate change that
	// needs that harness to grow another way to ask.
	ws := m.dockWorkspace()
	trail = fmt.Sprintf(" %d:%d ", m.workspaceDisplayNumber(ws), m.GetWorkspaceWindowCount(ws))

	// Passive project-tape badge: when the focused window is inside a directory
	// carrying a .tuios.tape, a small status marker rides in the dock. It is
	// informational only; it opens no dialog and runs nothing.
	if badge := m.tapeDockBadge(); badge != "" {
		tape = badge + " "
	}

	// Only the components the plan placed claim any room. Rendered width, not
	// byte length: Nerd Font glyphs and the caps are wider than their bytes.
	// The +4 is the margins and padding the block has always carried.
	if m.dockPlan.Has(config.DockComponentMode) && modeLabel != "" {
		width += lipgloss.Width(m.Settings.GetDockModeCapLeft()) +
			lipgloss.Width(modeLabel) +
			lipgloss.Width(m.Settings.GetDockModeCapRight())
	} else {
		modeLabel = ""
	}
	if m.dockPlan.Has(config.DockComponentTrail) {
		width += lipgloss.Width(trail)
	} else {
		trail = ""
	}
	// A link that is being dialed again outranks the workspace readout, and it
	// is drawn whether or not the plan lists the trail. The person has a frozen
	// pane in front of them, and one quiet line saying why is the least the
	// dock can do. A modal would be worse: it would cover the frame that is the
	// only picture of the session there is.
	if note := m.hostLinkNote(); note != "" {
		width -= lipgloss.Width(trail)
		trail = note
		width += lipgloss.Width(trail)
	}
	if m.dockPlan.Has(config.DockComponentTape) {
		width += lipgloss.Width(tape)
	} else {
		tape = ""
	}
	// The spotlight chip rides after the mode pill whether or not the plan
	// lists the mode: it is the way out of a dimmed screen, not a component.
	width += m.spotlightChipWidth()
	width += lipgloss.Width(m.calmChip())
	width += lipgloss.Width(m.keyModeChip())
	width += 4

	return modeLabel, trail, tape, width, modeInfo
}

// dockItemsWidth is the room every minimized entry needs laid out at once,
// including the single column between two of them. It is what the renderer
// builds, so the layout pass reserves against the same number the draw uses.
func dockItemsWidth(items []DockItem) int {
	w := 0
	for i, it := range items {
		if i > 0 {
			w++
		}
		w += it.Width
	}
	return w
}

// dockRightWidth is the width the right-hand block wants, and whether it gives
// way to the minimized entries when the bar is too narrow for both. A message
// does not: it holds the block for the few seconds it is up.
//
// A live message owns the right-hand block, ahead of the copy-mode help line
// and the system meters both. It is measured here rather than only at render
// time so the dock items are laid out against the room the message actually
// takes, and so mouse hit-testing (which shares this layout) agrees with what
// is drawn.
//
// This is also the fix for a message pushed while copy mode was active being
// silently dropped. The help line used to hold the block unconditionally, so
// the message was not crowded out, it was never rendered at all: a copy of
// something that failed, which is when a message matters most, went nowhere.
func (m *OS) dockRightWidth() (width int, yields bool) {
	if block, ok := m.dockNotificationBlock(m.GetRenderWidth(), 0); ok {
		return block.Width, false
	}
	// A mode's legend does not yield either. It is up only while the mode is,
	// and it says how to get out of the mode, which a minimized entry does
	// not. It asks for the room of every key, and the draw fits it to the
	// room it gets (see renderModeLegend).
	if legend := m.dockModeLegend(); len(legend) > 0 {
		return modeLegendWidth(legend), false
	}
	return m.calculateDockRightWidth(), true
}

// dockModeLegend is the mode legend the dock draws (see mode_legend.go), or
// nil when the dock does not list the copy-help component, which is the one
// that carries every mode's keys.
func (m *OS) dockModeLegend() []overlay.Hint {
	m.ensureDockPlan()
	if !m.dockPlan.Has(config.DockComponentCopyHelp) {
		return nil
	}
	return m.modeLegend()
}

// calculateDockRightWidth calculates the width of the right side of the dock
// when neither a message nor a mode legend holds it: the system meters and
// the custom cells.
func (m *OS) calculateDockRightWidth() int {
	m.ensureDockPlan()

	// The meters reserve the room they will draw in, and nothing when they are
	// off, which is the default. A flat 32 columns held for a readout the user
	// never turned on is the same inversion in its purest form: it was the
	// single largest claim on the bar and it drew nothing at all.
	parts := m.dockMeterParts()
	custom := m.dockCustomWidth(m.dockPlan.Right) + m.dockButtonsWidth(dockButtonsFit{shown: len(m.dockButtonRow())})
	if len(parts) == 0 {
		return custom
	}
	return custom + lipgloss.Width(strings.Join(parts, " ")) + dockSysInfoMargin
}

// dockMeterParts is the readouts the right block would draw, in the order they
// yield: the CPU graph goes first on a dock too narrow for both, because a
// clipped graph reads as noise where a clipped figure reads as a figure.
func (m *OS) dockMeterParts() []string {
	m.ensureDockPlan()
	var parts []string
	if m.Settings.ShowCPU && m.dockPlan.Has(config.DockComponentCPU) {
		parts = append(parts, m.GetCPUGraph())
	}
	if m.Settings.ShowRAM && m.dockPlan.Has(config.DockComponentRAM) {
		parts = append(parts, m.GetRAMUsage())
	}
	return parts
}

// dockNotificationBlock is the message block, or nothing when the dock does not
// list the notifications component. The takeover itself is unconditional: a
// message is a transient claim on the right-hand end rather than a cell, so
// where "notifications" sits in the list does not move it.
func (m *OS) dockNotificationBlock(barWidth, room int) (notifBlock, bool) {
	m.ensureDockPlan()
	if !m.dockPlan.Has(config.DockComponentNotifications) {
		return notifBlock{}, false
	}
	return m.renderNotificationBlock(barWidth, room)
}

// dockSysInfoMargin is the gap the meters keep from the bar's right-hand end,
// applied by the render style as a right margin.
const dockSysInfoMargin = 2

// dockItemMinNameCells is the fewest name cells an entry keeps when the names
// have to share the bar. Below it the entries are dropped instead, which is
// what the overflow marker stands for.
const dockItemMinNameCells = 6

// dockItemLabel is the text inside a dock pill, with the name at full length.
// Fitting happens in the layout: a bar with room draws the whole name, a
// crowded bar shortens the names together, and only then drops an entry.
func dockItemLabel(number int, name string) string {
	if name = printableTitle(name); name != "" {
		return fmt.Sprintf(" %d:%s ", number, name)
	}
	return fmt.Sprintf(" %d ", number)
}

// getDockItems returns all dock items (minimized windows in current workspace)
func (m *OS) getDockItems() []DockItem {
	m.ensureDockPlan()
	if !m.dockPlan.Has(config.DockComponentWindows) {
		return nil
	}
	dockWindows := m.MinimizedInOrder()

	// Build dock items
	items := make([]DockItem, 0, len(dockWindows))
	itemNumber := 1

	for _, windowIndex := range dockWindows {
		window := m.Windows[windowIndex]
		labelText := dockItemLabel(itemNumber, window.CustomName)

		// Calculate width: 2 for circles (left + right) + actual rendered label width
		// Use lipgloss.Width to get proper display width (handles Unicode, emojis, etc.)
		itemWidth := lipgloss.Width(m.Settings.GetDockPillLeftChar()) +
			lipgloss.Width(labelText) +
			lipgloss.Width(m.Settings.GetDockPillRightChar())

		items = append(items, DockItem{
			WindowIndex: windowIndex,
			Label:       labelText,
			Width:       itemWidth,
			Number:      itemNumber,
			Name:        printableTitle(window.CustomName),
		})

		itemNumber++
	}

	return items
}

// calculateItemPositions determines which items fit and their X positions
func (layout *DockLayout) calculateItemPositions(screenWidth int, allItems []DockItem) {
	if dockItemsWidth(allItems) <= max(screenWidth-layout.LeftWidth-layout.RightWidth, 0) {
		// All items fit.
		layout.VisibleItems = allItems
		layout.TruncatedCount = 0
		return
	}
	if shortenDockItemNames(max(screenWidth-layout.LeftWidth-layout.RightWidth, 0), allItems) {
		layout.VisibleItems = allItems
		layout.TruncatedCount = 0
		return
	}

	// Items don't fit, so truncate them.
	layout.truncateItems(screenWidth, allItems)
}

// shortenDockItemNames spreads the spare cells across the entries' names,
// rebuilding each label from its full name, and reports whether every entry
// fit at a length still worth reading. A name cut to the floor is the step
// before an entry is dropped.
//
// The even split this pass used to compute was a prediction, not a check: it
// subtracted each entry's padding as if that were the room a name gives up,
// then divided the rest evenly. The label's own chrome — the " 1: " around
// the name — was never subtracted, and a name shorter than the budget never
// uses its share, so the drawn labels came out wider than the room the pass
// was handed, and whatever sat to the right — the live message, mostly —
// paid the difference. The budget is now searched for real: the largest one
// whose drawn total fits.
func shortenDockItemNames(available int, allItems []DockItem) bool {
	// entryWidthAt is what the entry draws with its name held to b cells: the
	// circles it cannot lose plus a label rebuilt at that budget.
	entryWidthAt := func(item DockItem, b int) int {
		name := overlay.Truncate(item.Name, b)
		return item.Width - lipgloss.Width(item.Label) + lipgloss.Width(dockItemLabel(item.Number, name))
	}
	named := 0
	for _, item := range allItems {
		if item.Name != "" {
			named++
		}
	}
	if named == 0 {
		return false
	}
	longest := 0
	for _, item := range allItems {
		longest = max(longest, lipgloss.Width(item.Name))
	}
	totalAt := func(b int) int {
		total := 0
		for i, item := range allItems {
			if i > 0 {
				total++ // Space before item
			}
			total += entryWidthAt(item, b)
		}
		return total
	}
	// A name cut to more cells is never drawn narrower, so the total only
	// grows with the budget, and the largest budget that fits is found by
	// bisection. Trying every budget from the longest name down cost 3.5 ms
	// a frame with twelve named entries on a bar too narrow for them.
	lo, hi := dockItemMinNameCells, longest
	if hi < lo || totalAt(lo) > available {
		return false
	}
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if totalAt(mid) <= available {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	budget := lo
	for i := range allItems {
		item := &allItems[i]
		label := dockItemLabel(item.Number, overlay.Truncate(item.Name, budget))
		item.Width += lipgloss.Width(label) - lipgloss.Width(item.Label)
		item.Label = label
	}
	return true
}

// truncateItems calculates which items fit when space is limited
func (layout *DockLayout) truncateItems(screenWidth int, allItems []DockItem) {
	const truncationIndicatorWidth = 4 // " ..." width

	// Calculate max width available for items
	maxItemsWidth := max(screenWidth-layout.LeftWidth-layout.RightWidth-truncationIndicatorWidth-4, 0)

	// Find how many complete items fit
	currentWidth := 0
	visibleCount := 0

	for i, item := range allItems {
		itemWidthWithSpace := item.Width
		if i > 0 {
			itemWidthWithSpace++ // Space before item
		}

		if currentWidth+itemWidthWithSpace <= maxItemsWidth {
			currentWidth += itemWidthWithSpace
			visibleCount++
		} else {
			break
		}
	}

	// Set visible items
	if visibleCount > 0 {
		layout.VisibleItems = allItems[:visibleCount]
	} else {
		layout.VisibleItems = []DockItem{}
	}
	layout.TruncatedCount = len(allItems) - visibleCount
}

// nextSplitIndicator is the axis the next new window splits the focused pane
// along: "V" for side by side, "H" for stacked. A preselection decides it when
// one is set. Otherwise the tree's scheme does, for the focused pane, which is
// the pane a new window splits.
func (m *OS) nextSplitIndicator(focused *terminal.Window) string {
	switch m.PreselectionDir {
	case layout.PreselectionLeft, layout.PreselectionRight:
		return "V"
	case layout.PreselectionUp, layout.PreselectionDown:
		return "H"
	}
	tree := m.WorkspaceTrees[m.CurrentWorkspace]
	if tree == nil {
		return "V"
	}
	focusedIntID := 0
	if focused != nil {
		// A lookup, not GetWindowIntID: this runs while the dock is drawn and
		// must not hand out IDs.
		focusedIntID = m.WindowToBSPID[focused.ID]
	}
	return tree.NextSplitDirection(focusedIntID, m.GetBSPBounds(), m.separatorGap())
}
