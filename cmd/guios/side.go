package main

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	sideChanges = "changes"
	sideFiles   = "files"
)

const (
	defaultSide = 420
	minSide     = 300
	splitWidth  = 760
)

type sideState struct {
	sliding         bool
	focusNext       bool
	drag            float32
	barDrag         float32
	barW            float32
	crowded, forced bool
	rowW            float32
	coverWidth      float32
	edge            float32
	focused         bool
	changes         changesState
	files           filesState
	views           map[string]*sideView
	backup          backupState
	cf              *changesFrame
	theme           *editor.Theme
	themeKey        string
}

type sideView struct {
	workspace int
	pane      string
	find      bool
	kind      string
	file      *fileView
	full      bool
}

type changesState struct {
	base       string
	scope      string
	stamp      string
	busy       bool
	since      time.Time
	fetched    time.Time
	res        *proto.GitChanges
	err        string
	lists      map[string]*proto.GitChanges
	shown      string
	switched   time.Time
	files      map[string]*sideFile
	collapsed  map[string]bool
	focus      *sideFile
	places     map[string]*ui.ListState
	tree       []*treeNode
	treeOf     *proto.GitChanges
	treeClosed map[string]bool
	treePlaces map[string]*ui.ListState
	picked     string
	current    string
	reveal     string
}

type sideFile struct {
	pane, base string
	root       string
	edits      edited
	f          proto.GitFile
	d          *editor.DiffState
	patch      bool
	hash       string
	text       proto.GitText
	stamp      string
	busy       bool
	writing    bool
	err        string
}

func (a *App) sideTab() string {
	tab := a.prefs.Side
	if tab == "" {
		tab = a.prefs.SideTab
	}
	if tab != sideFiles {
		tab = sideChanges
	}
	return tab
}

func (a *App) showTab(tab string) {
	a.prefs.Side, a.prefs.SideTab = tab, tab
	a.savePrefs()
}

func (a *App) toggleSide(tab string) {
	if h := a.local(); h != nil && h.cl != nil {
		h.cl.Refresh()
	}
	s := a.session(a.selected)
	if a.prefs.Side == tab && a.rightShown() {
		a.prefs.Side, a.prefs.SideTab = "", tab
		a.side.forced = false
		if v := a.viewOf(s); v != nil && v.kind == tab {
			a.closeView(s)
		}
	} else {
		a.prefs.Side, a.prefs.SideTab = tab, tab
		a.side.forced = a.side.crowded
		if tab == sideChanges && s != nil {
			a.openView(s, sideChanges, nil)
			a.focusViewer()
		}
	}
	a.savePrefs()
}

func (a *App) toggleRight() {
	if a.rightShown() {
		a.prefs.Side, a.prefs.SideTab = "", a.prefs.Side
		a.side.forced = false
	} else {
		if a.prefs.Side == "" {
			a.prefs.Side = a.sideTab()
		}
		a.side.forced = a.side.crowded
	}
	a.savePrefs()
}

const minCards = 600

func (a *App) rightShown() bool {
	return a.prefs.Side != "" && (!a.side.crowded || a.side.forced)
}

func (a *App) viewOf(s *proto.Session) *sideView {
	if s == nil {
		return nil
	}
	v := a.side.views[s.ID]
	if v == nil || v.kind == "" {
		return nil
	}
	if v.workspace == 0 {
		v.workspace = s.Workspace
	}
	if v.workspace != s.Workspace {
		return nil
	}
	return v
}

func (a *App) viewerCovers(v *sideView, pane string) bool {
	w := a.side.rowW
	left := w - a.drawerWidth(w)
	b := a.cardBox[pane]
	return v.full || left <= 0 || b.W > 0 && b.X >= a.area.X+left
}

func (a *App) viewerBlocks(pane string) bool {
	s := a.session(a.selected)
	v := a.viewOf(s)
	return v != nil && s.PaneByID(pane) != nil && (v.pane != pane || a.viewerCovers(v, pane))
}

func (a *App) openView(s *proto.Session, kind string, f *fileView) {
	if a.side.views == nil {
		a.side.views = map[string]*sideView{}
	}
	v := a.side.views[s.ID]
	if v == nil {
		v = &sideView{}
		a.side.views[s.ID] = v
	}
	v.kind, v.workspace, v.pane, v.find = kind, s.Workspace, "", false
	if f != nil {
		if v.file != nil && v.file != f {
			v.file.look.close()
		}
		v.file = f
	}
}

func (a *App) closeView(s *proto.Session) {
	a.closeViewThen(s, nil)
}

func (a *App) closeViewThen(s *proto.Session, then func()) {
	v := a.viewOf(s)
	if v == nil {
		if then != nil {
			then()
		}
		return
	}
	a.askToSave(a.viewTargets(v), func() {
		v.kind = ""
		v.full = false
		if v.file != nil && v.file.look != nil {
			v.file.look.close()
			v.file.look = nil
		}
		if s.ID == a.selected && (a.side.focused || v.pane == "") {
			a.side.focused, a.side.focusNext = false, false
			a.focusTerminal()
		}
		if then != nil {
			then()
		}
	})
}

func (a *App) focusViewer() {
	if v := a.viewOf(a.session(a.selected)); v != nil {
		v.pane = ""
	}
	a.side.focusNext = true
	a.paneRef("side-card").Focus()
}

func (a *App) rightWidth() float32 {
	if w := a.prefs.RightWidth; w != 0 {
		return w
	}
	return defaultSidebar
}

func (a *App) rightHandle(c *ui.Context, right float32) {
	h := ui.Box(c.Key("resize-right")).Absolute().Right(right - 5).Top(0).Bottom(0).Width(9).Cursor(ui.CursorResizeColumn).KeepFocus()
	if dx, _, ok := h.Dragged(); ok {
		if a.side.barDrag == 0 {
			a.side.barDrag = a.rightWidth()
		}
		a.side.barDrag -= dx
		a.prefs.RightWidth = min(max(a.side.barDrag, minSidebar), maxSidebar)
	} else if a.side.barDrag != 0 && !h.Pressed() {
		a.side.barDrag = 0
		a.savePrefs()
	}
	if h.DoubleClicked() {
		a.prefs.RightWidth = 0
		a.savePrefs()
	}
}

func (a *App) rightSidebar(c *ui.Context, pal *palette, s *proto.Session, width float32) {
	tab := a.sideTab()
	w := width - 10
	shown := w
	if ownControls && a.win != nil && controlsW() > 0 {
		w -= controlsW() + 8
		shown = min(max(a.side.barW-a.side.edge-10-(controlsW()+8), 0), w)
	}
	ui.Row(c.Key("right-bar")).Height(topBar).Shrink(0).AlignItems(ui.Stretch).DragWindow().Children(func() {
		ui.Row(c.Key("shown")).Width(shown).Shrink(0).AlignItems(ui.Stretch).ClipX().Children(func() {
			tabsW := 4 + natural(c, locales.SideChanges(), fsBody, wMedium) + natural(c, locales.SideFiles(), fsBody, wMedium) + 2*2*tabPad + 2 + 2
			hideBtn := tabsW+sp1+hControl <= w
			ui.Row(c.Key("tabs")).Width(w).Shrink(0).AlignItems(ui.Center).Padding(0, 0, 0, 4).Gap(2).Children(func() {
				ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					a.tabButton(c, pal, sideChanges, locales.SideChanges(), tab)
					a.tabButton(c, pal, sideFiles, locales.SideFiles(), tab)
				})
				ui.Spacer(c)
				if hideBtn {
					ui.Row(c).Shrink(0).Children(func() {
						iconButton(c, "hide-right", sidebarRightIcon, a.tip(locales.RightSidebarHide(), "rightSidebar.toggle"), pal, a.toggleRight)
					})
				}
			})
		})
	})
	ui.Column(c.Key("tab-" + tab)).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		if tab == sideFiles {
			a.filesSide(c, pal, s)
		} else {
			a.changesSide(c, pal, s)
		}
	})
}

const tabPad = 8

func (a *App) tabButton(c *ui.Context, pal *palette, id, label, tab string) {
	b := ui.ButtonBase(c.Key("tab-"+id)).Height(26).Padding(0, tabPad).Radius(rRow).Center().Label(label)
	if pal.dark {
		b.Border(1, ui.Transparent)
	}
	bg, fg := ui.Transparent, pal.textMuted
	switch {
	case id == tab:
		bg, fg = pal.rowSelected, pal.text
		chosen(b, pal)
	case b.Hovered():
		bg, fg = pal.rowHover, pal.text
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: dHoverOut}))
	b.Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).TextColor(fg).SingleLine()
	})
	if b.Clicked() {
		a.showTab(id)
	}
}

func (a *App) drawerWidth(w float32) float32 {
	sw := a.prefs.SideWidth
	if sw == 0 {
		sw = max(defaultSide, w*drawerShare)
	}
	if w <= 0 {
		return sw
	}
	if w < minSide+drawerPeek+paneGap {
		return w
	}
	return min(sw, w-drawerPeek-paneGap)
}

const (
	drawerPeek  = 192
	drawerShare = 0.45
)

func (a *App) sideEdge(c *ui.Context, pal *palette, row float32) {
	d := ui.Box(c.Key("side-edge")).Width(paneGap).Shrink(0).Cursor(ui.CursorResizeColumn)
	if d.Hovered() || d.Pressed() {
		d.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 1.5, Y: r.Y + r.H/2 - 18, W: 3, H: 36}, pal.textFaint.Alpha(0.7), 1.5)
		})
	}
	if dx, _, ok := d.Dragged(); ok {
		if a.side.drag == 0 {
			a.side.drag = a.drawerWidth(row)
		}
		a.side.drag -= dx
		a.prefs.SideWidth = min(max(a.side.drag, minSide), max(row-drawerPeek-paneGap, minSide))
	} else if a.side.drag != 0 && !d.Pressed() {
		a.side.drag = 0
		a.savePrefs()
	}
	if d.DoubleClicked() {
		a.prefs.SideWidth = 0
		a.savePrefs()
	}
}

func (a *App) viewerCard(c *ui.Context, pal *palette, s *proto.Session, v *sideView, width float32) {
	card := floating(ui.Column(c.Key("side")).Width(width).Shrink(0).MinHeight(0).Radius(rPane).Clip().Background(pal.card), pal)
	card.Focusable().Bind(a.paneRef("side-card"))
	if card.PressedInside() || card.FocusWithin() && !a.side.focused {
		v.pane = ""
	}
	paneFocused := a.paneRef("ws-area").FocusWithin(c) || a.paneRef(a.focusOf(s)).FocusWithin(c)
	if a.side.focusNext || paneFocused && a.keyTarget().viewer {
		a.side.focusNext = false
		card.Focus()
	}
	a.side.focused = card.FocusWithin()
	keysRing(card, a.side.focused, pal, rPane)
	card.Children(func() {
		if v.kind == sideFiles && v.file != nil {
			if v.find && v.file.st != nil {
				v.find = false
				v.file.st.Run(editor.Find)
			}
			a.fileViewer(c, pal, s, v.file, width)
			if v.full {
				a.lookHints(c, pal, v.file.look)
			}
		} else {
			a.changesViewer(c, pal, s, width)
		}
	})
	if v.kind == sideFiles && v.file != nil {
		a.lookKeys(card, v, v.file.look)
	}
	if card.Shortcut(0, ui.KeyEscape) {
		a.closeView(s)
	}
	if card.Shortcut(ui.Cmd, ui.KeyS) {
		a.saveFocused(v)
	}
}

func (a *App) findInViewer(v *sideView) {
	if v.kind == sideChanges {
		if f := a.side.changes.focus; f != nil && f.d != nil {
			f.d.Run(editor.Find)
		}
		return
	}
	f := v.file
	if f == nil {
		return
	}
	if l := f.look; l != nil {
		if l.big != nil && l.current() == viewText {
			a.lookFind(l)
			return
		}
		i := slices.Index(l.views(), viewText)
		if i < 0 {
			return
		}
		a.setView(l, i)
	}
	if f.st == nil {
		f.fetched = time.Time{}
	}
	v.find = true
}

func (a *App) viewerHeader(c *ui.Context, pal *palette, s *proto.Session, svg *ui.SVG, title string, dirty bool, after, buttons func()) {
	ui.Row(c.Key("hdr")).Height(headerH).Shrink(0).AlignItems(ui.Center).Padding(0, 10, 0, 16).Gap(8).Children(func() {
		roomy := true
		if w := a.paneRef("side-card").Bounds(c).W; w > 0 && w < 280 {
			roomy = false
		}
		ui.Icon(c, svg).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
		oneLine(c, title, fsBody, wSemibold).TextColor(pal.text)
		if after != nil && roomy {
			after()
		}
		ui.Box(c.Key("drag")).Grow(1).AlignSelf(ui.Stretch).DragWindow()
		if buttons != nil {
			buttons()
		}
		sid := s.ID
		closeButton(c, pal, locales.SideClose(), dirty, func() { a.defer_(func() { a.closeView(a.session(sid)) }) })
		a.showRightButton(c, pal)
		if !a.stageShown {
			a.controlsRoom(c, 8)
		}
	})
}

func (a *App) showRightButton(c *ui.Context, pal *palette) {
	if !a.rightShown() {
		iconButton(c, "show-right", sidebarRightIcon, a.tip(locales.RightSidebarShow(), "rightSidebar.toggle"), pal, a.toggleRight)
	}
}

func (a *App) changesPanes(s *proto.Session) (here, turn *proto.Pane) {
	here = withGit(s, s.PaneByID(a.focusOf(s)))
	if here == nil {
		return nil, nil
	}
	if here.Turn != nil {
		return here, here
	}
	for i := range s.Panes {
		p := &s.Panes[i]
		if p.Turn != nil && (turn == nil || p.Turn.At > turn.Turn.At) {
			turn = p
		}
	}
	return here, turn
}

func withGit(s *proto.Session, p *proto.Pane) *proto.Pane {
	if p == nil || p.Git != nil {
		return p
	}
	dir := p.WorkDir()
	if dir == "" {
		return p
	}
	for i := range s.Panes {
		if g := s.Panes[i].Git; g != nil && withinDir(dir, g.Root) {
			cp := *p
			cp.Git = g
			return &cp
		}
	}
	return p
}

func withinDir(dir, root string) bool {
	root = strings.TrimRight(root, `/\`)
	if dir == root {
		return true
	}
	return strings.HasPrefix(dir, root+"/") || strings.HasPrefix(dir, root+`\`)
}

func (a *App) changesDir(s *proto.Session) string {
	here, turn := a.changesPanes(s)
	switch {
	case turn != nil && (a.side.changes.base == git.BaseTurn || here.Git == nil):
		return turn.Turn.Root
	case here != nil && here.Git != nil:
		return here.Git.Root
	}
	return ""
}

func changesScope(p *proto.Pane, base string) string {
	if base == git.BaseTurn && p.Turn != nil {
		return p.Turn.Root + "|" + p.Turn.Tree + "|" + base
	}
	if p.Git != nil {
		return p.Git.Root + "|" + base
	}
	return p.ID + "|" + base
}

func gitStamp(g *proto.GitInfo) string {
	if g == nil {
		return ""
	}
	return fmt.Sprint(g.Root, g.Head, g.Branch, g.Files, g.Added, g.Removed)
}

func sessionWorking(s *proto.Session) bool {
	for _, p := range s.Panes {
		if p.Status == proto.Working {
			return true
		}
	}
	return false
}

type changesFrame struct {
	title, detail       string
	bases, labels, tips []string
	pane                *proto.Pane
	scope               string
	list                *proto.GitChanges
	held                bool
	rows                []changeRow
	heads               []int
	ls                  *ui.ListState
}

func (a *App) changesFrameOf(c *ui.Context, s *proto.Session) *changesFrame {
	if a.side.cf != nil {
		return a.side.cf
	}
	cf := &changesFrame{}
	a.side.cf = cf
	ch := &a.side.changes
	here, turn := a.changesPanes(s)
	if !a.set.GitStatus {
		cf.title, cf.detail = locales.ChangesGitOff(), locales.ChangesGitOffDetail()
		return cf
	}
	if here == nil || here.Git == nil && turn == nil {
		cf.title, cf.detail = locales.ChangesNoRepo(), locales.ChangesNoRepoDetail()
		return cf
	}

	if turn != nil {
		cf.bases, cf.labels, cf.tips = append(cf.bases, git.BaseTurn), append(cf.labels, locales.ChangesTurn()), append(cf.tips, locales.ChangesTurnTip())
	}
	if here.Git != nil {
		cf.bases, cf.labels, cf.tips = append(cf.bases, git.BaseHead), append(cf.labels, locales.ChangesUncommitted()), append(cf.tips, locales.ChangesUncommittedTip())
		if d := here.Git.Default; d != "" {
			cf.bases, cf.labels, cf.tips = append(cf.bases, git.BaseBranch), append(cf.labels, locales.ChangesBranch()), append(cf.tips, locales.ChangesBranchTip(d))
		}
	}
	if !slices.Contains(cf.bases, ch.base) {
		ch.base = cf.bases[0]
	}
	pane := here
	if ch.base == git.BaseTurn {
		pane = turn
	}
	scope := changesScope(pane, ch.base)
	stamp := gitStamp(pane.Git)
	if pane.Turn != nil && ch.base == git.BaseTurn {
		stamp += "|" + pane.Turn.Tree
	}
	working := sessionWorking(s)
	stale := scope != ch.scope || stamp != ch.stamp || working && time.Since(ch.fetched) > 5*time.Second
	if stale && !ch.busy && a.hostOf(pane.ID).cl != nil {
		a.fetchChanges(scope, stamp, pane.ID, ch.base)
	}
	if working {
		c.After(5 * time.Second)
	}

	if scope != ch.shown {
		ch.shown, ch.switched = scope, c.Now()
	}
	list, current := ch.res, ch.res != nil && ch.scope == scope
	if !current && ch.lists[scope] != nil {
		list, current = ch.lists[scope], true
	}
	held := !current && list != nil && c.Now().Sub(ch.switched) < 400*time.Millisecond
	if !current && !held {
		list = nil
	}
	if held {
		c.After(400 * time.Millisecond)
	}
	cf.pane, cf.scope, cf.list, cf.held = pane, scope, list, held
	return cf
}

func (a *App) changesNone(c *ui.Context, pal *palette, cf *changesFrame) bool {
	ch := &a.side.changes
	res := cf.list
	switch {
	case cf.title != "":
		a.sideEmpty(c, pal, branchIcon, cf.title, cf.detail)
	case res == nil:
		if ch.err != "" && !ch.busy && ch.scope == cf.scope {
			a.sideMessage(c, pal, locales.ChangesCantRead(), ch.err)
		} else if c.Now().Sub(ch.switched) > 250*time.Millisecond {
			ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		} else {
			c.After(260 * time.Millisecond)
		}
	case len(res.Files) == 0 && cf.held:
	case len(res.Files) == 0:
		detail := map[string]string{git.BaseTurn: locales.ChangesNoneTurn(), git.BaseHead: locales.ChangesNoneUncommitted()}[a.side.changes.base]
		if a.side.changes.base == git.BaseBranch {
			detail = locales.ChangesNoneBranch(res.BaseName)
		}
		a.sideEmpty(c, pal, branchIcon, locales.ChangesNone(), detail)
	default:
		return false
	}
	return true
}

func (a *App) changesSide(c *ui.Context, pal *palette, s *proto.Session) {
	cf := a.changesFrameOf(c, s)
	ch := &a.side.changes
	if cf.title != "" {
		a.sideMessage(c, pal, cf.title, cf.detail)
		return
	}
	list := cf.list
	ui.Column(c.Key("bases")).Shrink(0).Padding(0, 12, 6, 12).Gap(6).AlignItems(ui.Stretch).Children(func() {
		if len(cf.bases) > 1 {
			segmentedIn(c, "base", &ch.base, cf.bases, cf.labels, true)
		}
		i := slices.Index(cf.bases, ch.base)
		ui.Row(c).Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
			if list == nil || len(list.Files) == 0 {
				ui.Text(c, cf.tips[i]).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(cf.tips[i])
				return
			}
			added, removed := 0, 0
			for _, f := range list.Files {
				added, removed = added+f.Added, removed+f.Removed
			}
			ui.Text(c, locales.ChangesFiles(len(list.Files))).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Shrink(0)
			a.lineCounts(c, pal, added, removed, 12.5)
			if ch.base == git.BaseBranch && list.BaseName != "" {
				ui.Text(c, locales.ChangesSince(list.BaseName)).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0)
			}
			ui.Spacer(c)
			if v := a.viewOf(s); v == nil || v.kind != sideChanges {
				iconButton(c, "show-diffs", diffIcon, locales.ChangesShowDiffs(), pal, func() {
					a.openView(s, sideChanges, nil)
					a.focusViewer()
				})
			}
		})
	})
	if a.changesNone(c, pal, cf) {
		return
	}
	box := ui.Column(c.Key("tree-" + cf.scope)).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	box.Opacity(box.Animate("held", 1-0.45*b2f(cf.held), dFade))
	box.Children(func() { a.changesTree(c, pal, s, cf) })
}

func (a *App) changesViewer(c *ui.Context, pal *palette, s *proto.Session, width float32) {
	cf := a.changesFrameOf(c, s)
	ch := &a.side.changes
	files := cf.list != nil && len(cf.list.Files) > 0
	dirty := false
	for _, sf := range ch.files {
		dirty = dirty || a.diffTarget(sf).dirty()
	}
	a.viewerHeader(c, pal, s, diffIcon, locales.SideChanges(), dirty, func() {
		if dir := a.changesDir(s); dir != "" {
			ui.Text(c, a.hostOf(s.ID).shortDir(dir)).FontSize(fsBody).TextColor(pal.textFaint).SingleLine().Ellipsis("…").Shrink(2).MinWidth(0).Tooltip(dir)
		}
	}, func() {
		if files {
			a.foldAllButton(c, pal, cf.scope, cf.list.Files)
		}
		split := a.diffSplit(width)
		layoutIcon, layoutTip := splitRightIcon, locales.ChangesSplit()
		if split {
			layoutIcon, layoutTip = splitDownIcon, locales.ChangesUnified()
		}
		iconButton(c, "layout", layoutIcon, layoutTip, pal, func() {
			set := a.set
			set.DiffLayout = "split"
			if split {
				set.DiffLayout = "unified"
			}
			a.applySettings(set)
		})
	})
	if a.changesNone(c, pal, cf) {
		return
	}
	res, scope := cf.list, cf.scope
	if !cf.held {
		a.syncFiles(c, scope, cf.pane, res.Root, res.Files)
	}
	if ch.places == nil {
		ch.places = map[string]*ui.ListState{}
	}
	ls := ch.places[scope]
	if ls == nil {
		ls = &ui.ListState{}
		ch.places[scope] = ls
	}
	var rows []changeRow
	heads := make([]int, len(res.Files))
	for i, f := range res.Files {
		heads[i] = len(rows)
		rows = append(rows, changeRow{f: f})
		if ch.files[scope+"|"+f.Path] != nil && !a.fileCollapsed(scope, f) {
			rows = append(rows, changeRow{f: f, diff: true})
		}
	}
	cf.rows, cf.heads, cf.ls = rows, heads, ls
	if ch.reveal != "" {
		if i := slices.IndexFunc(res.Files, func(f proto.GitFile) bool { return f.Path == ch.reveal }); i >= 0 {
			ls.ScrollTo(heads[i], ui.Start)
		}
		ch.reveal = ""
	}
	ls.Header = func(i int) bool { return !rows[i].diff }
	ls.Key = func(i int) any { return changeKey{rows[i].f.Path, rows[i].diff} }
	box := ui.Row(c.Key("files-" + scope)).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	box.Opacity(box.Animate("held", 1-0.45*b2f(cf.held), dFade))
	box.Children(func() {
		ui.List(c.Key("rows"), ls, len(rows), func(i int) {
			r := rows[i]
			if r.diff {
				a.fileDiff(c, pal, s, scope, r.f, width)
				return
			}
			gap := float32(sectionGap)
			if i+1 < len(rows) && rows[i+1].diff {
				gap = 0
			}
			ui.Column(c).FillWidth().AlignItems(ui.Stretch).Padding(0, 0, gap, 0).Background(pal.card).Children(func() {
				a.fileHeader(c, pal, scope, res.Root, r.f, func() {
					ls.ScrollIntoView(i)
				})
			})
		}).Grow(1).MinWidth(0).MinHeight(0).Padding(0, 0, 16, 0).ScrollbarInsets(stickyH, 0, 0, 0)
	})
}

type changeRow struct {
	f    proto.GitFile
	diff bool
}

type changeKey struct {
	path string
	diff bool
}

const (
	stickyH    = 32
	sectionGap = 6
)

func (a *App) syncFiles(c *ui.Context, scope string, pane *proto.Pane, root string, files []proto.GitFile) {
	ch := &a.side.changes
	if ch.files == nil || len(ch.files) > 400 {
		kept := map[string]*sideFile{}
		for k, sf := range ch.files {
			if a.diffTarget(sf).dirty() {
				kept[k] = sf
			}
		}
		ch.files = kept
	}
	stamp := gitStamp(pane.Git)
	asking := 0
	for _, sf := range ch.files {
		if sf.busy {
			asking++
		}
	}
	for _, f := range files {
		key := scope + "|" + f.Path
		sf := ch.files[key]
		if sf == nil {
			sf = &sideFile{pane: pane.ID, base: ch.base, f: f}
			ch.files[key] = sf
		}
		sf.root = root
		if a.fileCollapsed(scope, f) || sf.busy || sf.writing || a.hostOf(pane.ID).cl == nil {
			continue
		}
		known := sf.hash
		switch {
		case sf.d == nil && !sf.text.Binary && !sf.text.Large && sf.err == "":
			known = ""
		case sf.stamp != stamp && sf.base != git.BaseTurn:
			known = ""
		case sf.f != f:
		default:
			continue
		}
		if asking >= 4 {
			c.After(50 * time.Millisecond)
			return
		}
		asking++
		sf.f, sf.stamp = f, stamp
		a.fetchFile(sf, known)
	}
}

func (a *App) fileCollapsed(scope string, f proto.GitFile) bool {
	if v, ok := a.side.changes.collapsed[scope+"|"+f.Path]; ok {
		return v
	}
	return f.Binary || f.Added+f.Removed > 600
}

func (a *App) foldAllButton(c *ui.Context, pal *palette, scope string, files []proto.GitFile) {
	ch := &a.side.changes
	fold := slices.ContainsFunc(files, func(f proto.GitFile) bool { return !a.fileCollapsed(scope, f) })
	svg, label := collapseIcon, locales.ChangesCollapseFiles()
	if !fold {
		svg, label = expandIcon, locales.ChangesExpandFiles()
	}
	iconButton(c, "fold-all", svg, label, pal, func() {
		top := -1
		if ls := ch.places[scope]; ls != nil && fold {
			if first, _ := ls.Visible(); first >= 0 {
				for i, n := 0, 0; i < len(files) && n <= first; i++ {
					top = i
					n++
					if ch.files[scope+"|"+files[i].Path] != nil && !a.fileCollapsed(scope, files[i]) {
						n++
					}
				}
			}
		}
		if ch.collapsed == nil {
			ch.collapsed = map[string]bool{}
		}
		for _, f := range files {
			ch.collapsed[scope+"|"+f.Path] = fold
		}
		if top >= 0 {
			ch.places[scope].ScrollTo(top, ui.Start)
		}
	})
}

func (a *App) fileDiff(c *ui.Context, pal *palette, s *proto.Session, scope string, f proto.GitFile, width float32) {
	ch := &a.side.changes
	sf := ch.files[scope+"|"+f.Path]
	ui.Column(c).FillWidth().AlignItems(ui.Stretch).Padding(4, 0, sectionGap, 0).Children(func() {
		switch {
		case sf.err != "" && sf.d == nil:
			a.sectionNote(c, pal, locales.ChangesCantRead()+": "+sf.err)
		case sf.text.Binary:
			a.sectionNote(c, pal, locales.ChangesBinary())
		case sf.text.Large && sf.d == nil:
			a.sectionNote(c, pal, locales.ChangesTooLarge())
		case sf.d == nil:
			ui.Column(c.Key("loading")).Height(48).Center().Children(func() { ui.Spinner(c) })
		default:
			a.diffOptions(c, pal, s, sf, width)
			diff := editor.DiffView(c.Key("diff"), sf.d)
			if diff.FocusWithin() {
				ch.focus = sf
			}
		}
	})
}

func (a *App) fileHeader(c *ui.Context, pal *palette, scope, root string, f proto.GitFile, folding func()) {
	ch := &a.side.changes
	key := scope + "|" + f.Path
	collapsed := a.fileCollapsed(scope, f)
	hdr := ui.Row(c.Key("hdr")).Height(stickyH).Padding(0, 10, 0, 12).Gap(8).AlignItems(ui.Center).Background(pal.chip)
	if hdr.Hovered() {
		hdr.Background(pal.rowHover.Mix(pal.chip, 0.5))
	}
	tip := f.Path
	if f.OldPath != "" {
		tip = f.OldPath + " → " + f.Path
	}
	hdr.Tooltip(tip)
	if hdr.Clicked() {
		if folding != nil {
			folding()
		}
		if ch.collapsed == nil {
			ch.collapsed = map[string]bool{}
		}
		ch.collapsed[key] = !collapsed
	}
	hdr.Children(func() {
		chev := ui.Icon(c, chevronIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
		chev.Rotate(chev.AnimateTo("turn", 90*(1-b2f(collapsed)), ui.Snappy))
		a.statusBadge(c, pal, f.Status)
		dir, name := path.Split(f.Path)
		fg := pal.text
		if f.Status == "deleted" {
			fg = pal.textMuted
		}
		ui.Text(c, name).FontSize(fsBody).FontWeight(wSemibold).TextColor(fg).SingleLine().Ellipsis("…").Shrink(0).MaxWidth(260)
		if sf := ch.files[key]; sf != nil && a.diffTarget(sf).dirty() {
			ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(pal.textMuted).Description(locales.ViewerUnsaved())
		}
		ui.Text(c, strings.TrimSuffix(dir, "/")).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if f.Binary {
			ui.Text(c, locales.ChangesBinary()).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
		} else {
			a.lineCounts(c, pal, f.Added, f.Removed, 12)
		}
		if f.Status != "deleted" {
			full := filepath.Join(root, filepath.FromSlash(f.Path))
			iconButton(c, "open", openFileIcon, locales.ChangesOpenFile(), pal, func() { a.openPath(full) })
		}
	})
}

func (a *App) sectionNote(c *ui.Context, pal *palette, text string) {
	ui.Text(c, text).FontSize(fsSmall).TextColor(pal.textMuted).Padding(10, 12).LineHeight(1.4)
}

func (a *App) fetchChanges(scope, stamp, pane, base string) {
	ch := &a.side.changes
	ch.busy, ch.since = true, time.Now()
	if ch.scope != scope {
		ch.err = ""
	}
	cl := a.hostOf(pane).cl
	if cl == nil {
		ch.busy = false
		return
	}
	go func() {
		var res proto.GitChanges
		err := cl.Call("git.changes", proto.GitParams{Pane: pane, Base: base}, &res)
		a.update(func() {
			ch.busy, ch.fetched = false, time.Now()
			ch.scope, ch.stamp = scope, stamp
			if err != nil {
				ch.res, ch.err = nil, err.Error()
				delete(ch.lists, scope)
				return
			}
			ch.res, ch.err = &res, ""
			if ch.lists == nil || len(ch.lists) > 12 {
				ch.lists = map[string]*proto.GitChanges{}
			}
			ch.lists[scope] = &res
		})
	}()
}

func (a *App) statusBadge(c *ui.Context, pal *palette, status string) {
	letter, col := a.statusLetter(pal, status)
	ui.Box(c).Size(18, 18).Radius(rChip).Shrink(0).Center().Background(col.Alpha(0.14)).Children(func() {
		ui.Text(c, letter).FontSize(fsCaption).FontWeight(wSemibold).TextColor(col).SingleLine()
	})
}

func (a *App) statusLetter(pal *palette, status string) (string, ui.Color) {
	added, removed, modified := a.diffColors(pal)
	switch status {
	case "added":
		return "A", added
	case "deleted":
		return "D", removed
	case "renamed":
		return "R", modified
	case "type":
		return "T", modified
	}
	return "M", modified
}

func (a *App) lineCounts(c *ui.Context, pal *palette, added, removed int, size float32) {
	if added == 0 && removed == 0 {
		return
	}
	plus, minus, _ := a.diffColors(pal)
	ui.Row(c).Gap(5).Shrink(0).Children(func() {
		if added > 0 {
			ui.Text(c, "+"+itoa(added)).FontSize(size).FontFeatures("tnum").TextColor(plus).SingleLine()
		}
		if removed > 0 {
			ui.Text(c, "−"+itoa(removed)).FontSize(size).FontFeatures("tnum").TextColor(minus).SingleLine()
		}
	})
}

func (a *App) diffColors(pal *palette) (added, removed, modified ui.Color) {
	light, dark := a.termThemes()
	t := light
	if pal.dark {
		t = dark
	}
	return t.Palette[2], t.Palette[1], t.Palette[3]
}

func (a *App) codeTheme(c *ui.Context, pal *palette) *editor.Theme {
	added, removed, modified := a.diffColors(pal)
	key := fmt.Sprint(pal.dark, added, removed, modified)
	if a.side.theme == nil || a.side.themeKey != key {
		t := editor.DefaultTheme(c.Theme())
		t.Background, t.Text = pal.card, pal.text
		t.Added, t.Deleted, t.Modified = added, removed, modified
		a.side.theme, a.side.themeKey = t, key
	}
	return a.side.theme
}

func (a *App) sideMessage(c *ui.Context, pal *palette, title, detail string) {
	emptyBlock(c, pal, nil, title, detail, false, nil)
}

func (a *App) sideEmpty(c *ui.Context, pal *palette, icon *ui.SVG, title, detail string) {
	emptyBlock(c, pal, icon, title, detail, false, nil)
}

func (a *App) fetchFile(sf *sideFile, known string) {
	cl := a.hostOf(sf.pane).cl
	if cl == nil {
		return
	}
	sf.busy = true
	go func() {
		var t proto.GitText
		err := cl.Call("git.file", proto.GitParams{Pane: sf.pane, Base: sf.base, Path: sf.f.Path, OldPath: sf.f.OldPath, Known: known}, &t)
		a.update(func() {
			sf.busy = false
			if err != nil {
				sf.err = err.Error()
				return
			}
			sf.err = ""
			if !t.Same {
				a.showText(sf, t)
			}
		})
	}()
}

func (a *App) showText(sf *sideFile, t proto.GitText) {
	sf.text = proto.GitText{Binary: t.Binary, Large: t.Large}
	if sf.d != nil && !sf.patch && !t.Binary && !t.Large && (sf.d.New.Modified() || sf.edits.saving) {
		replaceText(sf.d.Old, t.Old)
		return
	}
	sf.hash = t.Hash
	switch {
	case t.Binary || t.Large && t.Patch == "":
		sf.d, sf.patch = nil, false
	case t.Large:
		sf.d, sf.patch = &editor.DiffState{}, true
		if files, err := editor.ParsePatch(t.Patch); err == nil && len(files) > 0 {
			sf.d.SetPatch(files[0])
		}
	case sf.d == nil || sf.patch:
		lang := editor.LanguageFor(path.Base(sf.f.Path))
		old, now := editor.NewBuffer(t.Old), editor.NewBuffer(t.New)
		old.SetLanguage(lang)
		now.SetLanguage(lang)
		sf.d, sf.patch = &editor.DiffState{Old: old, New: now}, false
		h := a.hostOf(sf.pane)
		a.restoreEdit(sideChanges, h, h.joinPath(sf.root, sf.f.Path), now, &sf.hash)
	default:
		replaceText(sf.d.Old, t.Old)
		replaceText(sf.d.New, t.New)
		sf.d.New.MarkSaved()
	}
}

func replaceText(b *editor.Buffer, text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	cur := b.String()
	if cur == text {
		return
	}
	p := 0
	for p < len(cur) && p < len(text) && cur[p] == text[p] {
		p++
	}
	for p > 0 && p < len(cur) && !utf8.RuneStart(cur[p]) {
		p--
	}
	q := 0
	for q < len(cur)-p && q < len(text)-p && cur[len(cur)-1-q] == text[len(text)-1-q] {
		q++
	}
	for q > 0 && !utf8.RuneStart(cur[len(cur)-q]) {
		q--
	}
	b.Edit(editor.Edit{Start: p, End: len(cur) - q, Text: text[p : len(text)-q]})
}

func (a *App) diffSplit(width float32) bool {
	switch a.set.DiffLayout {
	case "split":
		return true
	case "unified":
		return false
	}
	return width >= splitWidth
}

func (a *App) diffOptions(c *ui.Context, pal *palette, s *proto.Session, sf *sideFile, width float32) {
	d := sf.d
	d.FitContent = true
	d.Font = ui.Font{Family: a.termFamily(), Size: max(a.set.FontSize-1, 10)}
	d.Theme = a.codeTheme(c, pal)
	d.Layout = editor.DiffUnified
	if a.diffSplit(width) {
		d.Layout = editor.DiffSplit
	}
	working := sessionWorking(s)
	d.Editable = !sf.patch && !sf.writing && sf.f.Status != "deleted"
	d.RenderSeparator = func(c *ui.Context, sep ui.Element, s *editor.DiffSeparator) { a.separator(c, pal, sep, s) }
	d.HunkActions = sf.base == git.BaseTurn && !sf.patch && !working && !sf.writing
	d.RenderHunkActions = func(c *ui.Context, bar ui.Element, h *editor.DiffHunkActions) {
		floating(bar.Gap(2).Padding(3).Radius(rControl).Background(pal.popover).AlignItems(ui.Center), pal)
		bar.Children(func() {
			if hunkButton(c, "revert", revertIcon, locales.ChangesRevert(), locales.ChangesRevertTip(), pal) {
				h.Revert()
				a.writeBack(sf)
			}
			if hunkButton(c, "keep", checkIcon, locales.ChangesKeep(), locales.ChangesKeepTip(), pal) {
				h.Keep()
			}
		})
	}
}

func (a *App) separator(c *ui.Context, pal *palette, sep ui.Element, s *editor.DiffSeparator) {
	sep.Children(func() {
		ui.Row(c).Grow(1).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(2).Padding(0, 12, 0, 5).Children(func() {
			if s.Lines == 0 {
				ui.Text(c, s.Header).Font(s.Font().Family).FontSize(s.Font().Size-1).TextColor(pal.textFaint).SingleLine().Shrink(1).Padding(0, 7)
				return
			}
			expand := func(fn func()) func() {
				return func() {
					if c.Modifiers()&ui.Shift != 0 {
						fn = s.ExpandAll
					}
					fn()
				}
			}
			chevron := func(key string, svg *ui.SVG, label string, fn func()) {
				b := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(rRow).Center().TextColor(pal.textMuted).Label(label).Tooltip(label)
				if b.Hovered() || b.Pressed() {
					b.Background(pal.rowHover).TextColor(pal.text)
				}
				b.Children(func() { ui.Icon(c, svg).Size(12, 12) })
				if b.Clicked() {
					expand(fn)()
				}
			}
			switch {
			case s.First:
				chevron("up", chevronUpIcon, locales.ChangesExpandUp(), s.ExpandUp)
			case s.Last:
				chevron("down", chevronDownIcon, locales.ChangesExpandDown(), s.ExpandDown)
			case s.Lines <= s.Step:
				chevron("all", chevronIcon, locales.ChangesExpandAll(), s.ExpandAll)
			default:
				chevron("down", chevronDownIcon, locales.ChangesExpandDown(), s.ExpandDown)
				chevron("up", chevronUpIcon, locales.ChangesExpandUp(), s.ExpandUp)
			}
			label := locales.ChangesUnmodified(s.Lines)
			b := ui.ButtonBase(c.Key("lines")).Height(24).Padding(0, 4).Radius(rRow).AlignItems(ui.Center).Label(label).Tooltip(locales.ChangesExpandAll())
			b.Children(func() {
				fg := pal.textFaint
				if b.Hovered() {
					fg = pal.textMuted
				}
				ui.Text(c, label).FontSize(fsSmall).TextColor(fg).SingleLine()
			})
			if b.Clicked() {
				s.ExpandAll()
			}
		})
	})
}

func hunkButton(c *ui.Context, key string, svg *ui.SVG, label, tip string, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 8).Gap(5).Radius(rRow).AlignItems(ui.Center).
		TextColor(pal.textMuted).Label(label).Tooltip(tip)
	if b.Hovered() || b.Pressed() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() {
		ui.Icon(c, svg).Size(14, 14)
		ui.Text(c, label).FontSize(fsSmall).FontWeight(wMedium).SingleLine()
	})
	return b.Clicked()
}

func (a *App) writeBack(sf *sideFile) {
	cl := a.hostOf(sf.pane).cl
	if cl == nil {
		return
	}
	text, v := bufferText(sf.d.New), sf.d.New.Version()
	sf.writing, sf.edits.saving = true, true
	go func() {
		var hash string
		err := cl.Call("git.revert", proto.GitWriteParams{Pane: sf.pane, Base: sf.base, Path: sf.f.Path, Hash: sf.hash, Text: text}, &hash)
		a.update(func() {
			sf.writing, sf.edits.saving = false, false
			if err != nil {
				a.toast(locales.ChangesRevertFailed(err.Error()))
				sf.d.New.MarkSaved()
				a.fetchFile(sf, "")
				return
			}
			sf.hash = hash
			if sf.d.New.Version() == v {
				sf.d.New.MarkSaved()
			}
		})
	}()
}
