package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const paneGap = 8

func (a *App) paneRef(id string) *ui.Handle {
	if a.refs == nil {
		a.refs = map[string]*ui.Handle{}
	}
	h := a.refs[id]
	if h == nil {
		h = &ui.Handle{}
		a.refs[id] = h
	}
	return h
}

func (a *App) focusOf(s *proto.Session) string {
	if id := a.focus[s.ID]; id != "" && s.PaneByID(id) != nil {
		return id
	}
	if p := s.FocusPane(); p != nil {
		return p.ID
	}
	return ""
}

func shownPanes(s *proto.Session) []string {
	p := s.PaneByID(s.Zoomed)
	if p == nil && (s.Layout != nil || s.Arrange != nil) && len(s.Panes) > 1 {
		ids := make([]string, len(s.Panes))
		for i, p := range s.Panes {
			ids[i] = p.ID
		}
		return ids
	}
	if p == nil {
		p = s.FocusPane()
	}
	if p == nil {
		return nil
	}
	return []string{p.ID}
}

func (a *App) setFocus(s *proto.Session, pane string) {
	if v := a.viewOf(s); v != nil && !a.viewerCovers(v, pane) {
		v.pane = pane
	}
	if a.focus == nil {
		a.focus = map[string]string{}
	}
	if a.focus[s.ID] == pane && s.Focus == pane {
		return
	}
	a.focus[s.ID] = pane
	s.Focus = pane
	if a.focusAsk == nil {
		a.focusAsk = map[string]string{}
	}
	a.focusAsk[s.ID] = pane
	if pane != a.wantFocus {
		a.wantFocus = ""
	}
	if s.Zoomed != "" {
		s.Zoomed = pane
	}
	a.ensureTerm(pane)
	a.touch(pane)
	sid, scrolling := s.ID, s.LayoutMode == "scrolling"
	a.call(s.ID, "focus", proto.FocusParams{Session: s.ID, Pane: pane}, func(err error) {
		if a.focusAsk[sid] == pane {
			delete(a.focusAsk, sid)
		}
		if err == nil && scrolling {
			a.arrange(a.session(sid), "scroll.reveal", func(p *proto.ArrangeParams) { p.Pane = pane })
		}
	})
}

const typedQuiet = 300 * time.Millisecond

func (a *App) adoptDaemonFocus(prev map[string]string) {
	now := time.Now()
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		old, ok := prev[s.ID]
		if !ok || s.Focus == "" || s.Focus == old || s.Focus == a.focus[s.ID] || s.PaneByID(s.Focus) == nil {
			continue
		}
		if a.focusAsk[s.ID] != "" {
			continue
		}
		if a.keyPane != s.Focus && s.PaneByID(a.keyPane) != nil && now.Sub(a.keyAt) < typedQuiet {
			continue
		}
		keyAudit("focus", "daemon", s.Focus)
		if a.focus == nil {
			a.focus = map[string]string{}
		}
		a.focus[s.ID] = s.Focus
		if s.ID == a.selected {
			a.ensureTerm(s.Focus)
			a.touch(s.Focus)
			a.focusTerminal()
		}
	}
}

func (a *App) focusTerminal() {
	if a.quick.drop {
		a.holdScratch()
	}
	a.moveKeys("focus")
}

func (a *App) panes(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, right bool) {
	if len(s.Panes) == 0 {
		a.emptyWorkspace(c, pal, bar, shown, s)
		return
	}
	view, sig := s.ID+"/"+strconv.Itoa(s.Workspace), layoutSig(s)
	if a.layoutDrag.split != "" {
		c.DisableAnimations()
		a.motion.layout = sig
	}
	a.watchPanes(view, sig)
	a.reportGrid(c, a.hostOf(s.ID), a.paneRef("ws-area").Bounds(c))
	area := ui.Column(c.Key("ws-slide")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	sl, k := a.slideOf(c, s)
	if sl == nil {
		a.area = a.paneRef("ws-area").Bounds(c)
	} else {
		area.Clip()
	}
	area.Children(func() {
		ws := ui.Column(c.Key("ws-" + view)).Grow(1).Basis(0).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
		if a.side.coverWidth > 0 && a.stageShown {
			area.ClipX()
			ws.MinWidth(a.side.coverWidth)
		}
		switch {
		case sl == nil:
		case s.Workspace == sl.to:
			a.frozenPanes(c, pal, &sl.from, "ws-out", -sl.dir*sl.w*k, sl.w, sl.h)
			ws.Translate(sl.dir*sl.w*(1-k), 0)
		default:
			a.frozenPanes(c, pal, sl.incoming, "ws-in", sl.dir*sl.w*(1-k), sl.w, sl.h)
			ws.Translate(-sl.dir*sl.w*k, 0)
		}
		a.workspacePanes(c, pal, bar, shown, s, right, ws)
	})
}

func (a *App) workspacePanes(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, right bool, ws ui.Element) {
	ws.Bind(a.paneRef("ws-area")).Children(func() {
		if s.PaneByID(s.Zoomed) == nil && s.Arrange != nil && len(s.Panes) > 1 {
			a.arranged(c, pal, bar, shown, s, right)
			return
		}
		a.tiled(c, pal, bar, shown, s, right)
	})
}

func layoutSig(s *proto.Session) string {
	var b strings.Builder
	b.WriteString(s.Zoomed)
	if z := s.PaneByID(s.Zoomed); z == nil && s.Layout != nil && len(s.Panes) > 1 {
		var walk func(l *proto.Layout)
		walk = func(l *proto.Layout) {
			if l.Leaf() {
				b.WriteString(" ")
				b.WriteString(l.Pane)
				return
			}
			fmt.Fprintf(&b, " (%t %.3f", l.Row, l.Ratio)
			walk(l.A)
			walk(l.B)
			b.WriteString(")")
		}
		walk(s.Layout)
	} else if p := s.FocusPane(); z == nil && p != nil {
		b.WriteString(" ")
		b.WriteString(p.ID)
	}
	if ar := s.Arrange; ar != nil && s.PaneByID(s.Zoomed) == nil {
		for _, p := range s.Panes {
			if r, ok := ar.Rects[p.ID]; ok {
				fmt.Fprintf(&b, " %s %d %d %d %d", p.ID, r.X, r.Y, r.W, r.H)
			}
		}
	}
	return b.String()
}

func (a *App) divider(c *ui.Context, pal *palette, s *proto.Session, l *proto.Layout, key string, r ui.Rect, w, h float32) {
	d := ui.Box(c.Key("div-" + key)).Absolute().Left(r.X).Top(r.Y).Width(r.W).Height(r.H).KeepFocus()
	if l.Row {
		d.Cursor(ui.CursorResizeColumn)
	} else {
		d.Cursor(ui.CursorResizeRow)
	}
	if d.Hovered() || d.Pressed() {
		d.Draw(func(p *ui.Painter, r ui.Rect) {
			if l.Row {
				p.Fill(ui.Rect{X: r.X + r.W/2 - 1.5, Y: r.Y + r.H/2 - 18, W: 3, H: 36}, pal.textFaint.Alpha(0.7), 1.5)
			} else {
				p.Fill(ui.Rect{X: r.X + r.W/2 - 18, Y: r.Y + r.H/2 - 1.5, W: 36, H: 3}, pal.textFaint.Alpha(0.7), 1.5)
			}
		})
	}
	if dx, dy, ok := d.Dragged(); ok {
		size, delta := w, dx
		if !l.Row {
			size, delta = h, dy
		}
		if size > 0 {
			if a.layoutDrag.split != key {
				r := l.Ratio
				if r <= 0 || r >= 1 {
					r = 0.5
				}
				a.layoutDrag.session, a.layoutDrag.split, a.layoutDrag.ratio = s.ID, key, r
			}
			a.layoutDrag.ratio += float64(delta / size)
			l.Ratio = math.Min(math.Max(a.layoutDrag.ratio, 0.12), 0.88)
		}
	} else if a.layoutDrag.split == key && !d.Pressed() {
		a.layoutDrag.session, a.layoutDrag.split = "", ""
		a.setSplitRatio(s, l)
	}
	if d.DoubleClicked() {
		l.Ratio = 0.5
		a.setSplitRatio(s, l)
	}
}

func (a *App) paneCard(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, p *proto.Pane, top, left, right, multi bool) {
	focused := p.ID == a.focusOf(s)
	bg := pal.card
	dim := float32(1)
	if a.spotlight && multi && !focused {
		dim = 0.28
	}
	card := ui.Column(c.Key("pane-" + p.ID)).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Radius(rPane).Clip().Bind(a.paneRef("card-" + p.ID))
	if !a.motion.placed[p.ID] {
		card.Transition(paneTransition(p.ID))
	}
	a.motion.notePane(p.ID)
	if dim < 1 {
		card.Opacity(dim)
	}
	paned(card.Background(card.AnimateColor("bg", bg, ui.Animation{Duration: dFade})), pal)
	if b := a.paneRef("card-" + p.ID).Bounds(c); b.W > 0 {
		if a.cardBox == nil {
			a.cardBox = map[string]ui.Rect{}
		}
		a.cardBox[p.ID] = b
	}
	if v := a.viewOf(s); v != nil {
		if a.viewerCovers(v, p.ID) {
			card.IgnoreInput(true)
			if v.pane == p.ID {
				v.pane = ""
			}
		}
		focused = focused && v.pane == p.ID
	}
	hovered := card.Hovered()
	if a.set.FocusFollowsMouse && multi {
		a.followMouse(c, s, p, card, hovered, focused)
	}
	if !hovered && top && right {
		hovered = underControls(card, a.paneRef("card-"+p.ID).Bounds(c).W)
	}
	if (card.Pressed() || card.PressedInside()) && (p.Browser() || c.Modifiers() != ui.Cmd|ui.Shift) {
		if !focused {
			a.setFocus(s, p.ID)
			focused = true
		}
		if !card.FocusWithin() {
			a.paneRef(p.ID).Focus()
		}
	}

	zone := zoneNone
	if multi {
		if d, over := ui.DragOver[paneDrag](card); over && d.session == s.ID && d.pane != p.ID {
			if x, y, in := card.PointerPosition(); in {
				b := a.paneRef("card-" + p.ID).Bounds(c)
				zone = zoneAt(x/max(b.W, 1), y/max(b.H, 1))
			}
		}
		if d, ok := ui.Drop[paneDrag](card); ok && d.session == s.ID && d.pane != p.ID {
			sid, target := s.ID, p.ID
			drop := a.lastZone
			if g := a.motion.ghost; g.pane == d.pane {
				a.motion.landing = g
			}
			a.defer_(func() { a.movePane(sid, d.pane, target, drop) })
		}
	}
	if z := a.gestureZone(c, s, p); z != zoneNone {
		zone = z
	}
	if zone != zoneNone {
		a.lastZone = zone
	}

	dragging := a.gestureMoving(s, p)
	card.Children(func() {
		if p.Browser() {
			dragging = a.paneBrowser(c, pal, bar, shown, s, p, top, left, right, multi, focused, hovered)
		} else if p.Surface != "" {
			dragging = a.paneHeader(c, pal, bar, shown, s, p, top, left, right, multi, focused, hovered) || dragging
			a.stackRows(c, pal, s, p, true)
			a.paneTML(c, pal, p)
			a.stackRows(c, pal, s, p, false)
		} else {
			dragging = a.paneHeader(c, pal, bar, shown, s, p, top, left, right, multi, focused, hovered) || dragging
			a.stackRows(c, pal, s, p, true)
			a.paneTerminal(c, pal, s, p)
			a.stackRows(c, pal, s, p, false)
		}
		if multi && !p.Browser() && a.set.DimUnfocused {
			v := ui.Box(c.Key("veil")).Absolute().Top(paneHeaderH(top)).Left(0).Right(0).Bottom(0).PassThrough().Background(pal.card.Alpha(0.18))
			v.Opacity(v.Animate("on", b2f(!focused), dFade))
		}
		if zone != zoneNone {
			a.dropPreview(c, pal, p.ID, zone)
		}
		if multi && focused {
			ui.Box(c.Key("edge")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Radius(rPane).InsetShadow(0, 0, 0, 1, pal.edgeHigh)
		}
		if a.mf[p.ID] && !focused {
			ui.Box(c.Key("mf-edge")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Radius(rPane).Border(1, pal.accent.Alpha(0.55))
		}
	})

	if k := card.AnimateTo("drag", b2f(dragging), motionQuick); k > 0 {
		card.Cache().Opacity(1-0.6*k).Scale(1-0.015*k, 1-0.015*k)
	}
}

func (a *App) followMouse(c *ui.Context, s *proto.Session, p *proto.Pane, card ui.Element, hovered, focused bool) {
	x, y, over := card.PointerPosition()
	if !over {
		if a.hoverPane == p.ID {
			a.hoverPane = ""
		}
		return
	}
	b := a.paneRef("card-" + p.ID).Bounds(c)
	at := [2]float32{b.X + x, b.Y + y}
	moved := at != a.hoverAt
	a.hoverAt = at
	if !hovered || a.hoverPane == p.ID {
		return
	}
	a.hoverPane = p.ID
	if moved && !focused {
		a.setFocus(s, p.ID)
		a.paneRef(p.ID).Focus()
	}
}

type paneDrag struct{ session, pane string }

type dropZone int

const (
	zoneNone dropZone = iota
	zoneLeft
	zoneRight
	zoneUp
	zoneDown
	zoneSwap
)

func zoneAt(u, v float32) dropZone {
	if u > 0.3 && u < 0.7 && v > 0.3 && v < 0.7 {
		return zoneSwap
	}
	best, zone := u, zoneLeft
	for _, e := range []struct {
		d float32
		z dropZone
	}{{1 - u, zoneRight}, {v, zoneUp}, {1 - v, zoneDown}} {
		if e.d < best {
			best, zone = e.d, e.z
		}
	}
	return zone
}

func (z dropZone) side() string {
	return [...]string{"", "left", "right", "up", "down", ""}[z]
}

func (a *App) dropPreview(c *ui.Context, pal *palette, target string, zone dropZone) {
	key := target
	a.previewShown = true
	if a.previewKey != key {
		a.previewKey, a.previewSince = key, c.Now()
	}
	r := [...][4]float32{
		zoneLeft:  {0, 0, 50, 100},
		zoneRight: {50, 0, 50, 100},
		zoneUp:    {0, 0, 100, 50},
		zoneDown:  {0, 50, 100, 50},
		zoneSwap:  {0, 0, 100, 100},
	}[zone]
	label, glyph := map[dropZone]string{
		zoneLeft: locales.PaneSplitLeft(), zoneRight: locales.ActionSplitRight(), zoneUp: locales.PaneSplitUp(), zoneDown: locales.ActionSplitDown(), zoneSwap: locales.PaneSwap(),
	}[zone], splitRightIcon
	if zone == zoneUp || zone == zoneDown {
		glyph = splitDownIcon
	}
	if zone == zoneSwap {
		glyph = swapIcon
	}
	fadeIn := min(float32(c.Now().Sub(a.previewSince))/float32(140*time.Millisecond), 1)
	if fadeIn < 1 {
		c.AnimationFrame()
	}
	spring := ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.12}}
	o := ui.Column(c.Key("drop")).Absolute().PassThrough().Padding(8).Opacity(fadeIn)
	o.LeftPercent(o.AnimateTo("l", r[0], spring)).TopPercent(o.AnimateTo("t", r[1], spring)).
		WidthPercent(o.AnimateTo("w", r[2], spring)).HeightPercent(o.AnimateTo("h", r[3], spring))
	o.Children(func() {
		room := ui.Column(c).Grow(1).Radius(rPane).AlignItems(ui.Center).
			Background(pal.accent.Alpha(0.08)).InsetShadow(0, 0, 0, 1.5, pal.accent.Alpha(0.7))
		room.Children(func() {
			ui.Box(c).HeightPercent(22).Shrink(0)
			pill := ui.Row(c).Height(30).Padding(0, 12).Gap(7).Radius(15).AlignItems(ui.Center).
				Background(pal.accentFill).TextColor(pal.accentInk)
			floating(pill, pal).Children(func() {
				ui.Icon(c, glyph).Size(14, 14)
				ui.Text(c, label).FontSize(fsBody).FontWeight(wSemibold).SingleLine()
			})
			pill.AnimatePose(ui.Pose{Scale: 0.9 + 0.1*fadeIn}, ui.Snappy)
		})
	})
}

func (a *App) movePane(sid, pane, target string, zone dropZone) {
	s := a.session(sid)
	if s == nil || zone == zoneNone {
		return
	}
	if s.Layout == nil || s.Arrange != nil && s.Arrange.Rects[pane] != (proto.Rect{}) {
		if s.Arrange != nil {
			a.arrange(s, "swap", func(p *proto.ArrangeParams) { p.Pane, p.Target = pane, target })
		}
		return
	}
	if zone == zoneSwap {
		s.Layout = s.Layout.Swap(pane, target)
		a.arrange(s, "swap", func(p *proto.ArrangeParams) { p.Pane, p.Target = pane, target })
	} else {
		s.Layout = s.Layout.Move(pane, target, zone.side())
		a.arrange(s, "move", func(p *proto.ArrangeParams) { p.Pane, p.Target, p.Mode = pane, target, zone.side() })
	}
	s.Zoomed = ""
	a.setFocus(s, pane)
	a.paneRef(pane).Focus()
}

func (a *App) setSplitRatio(s *proto.Session, l *proto.Layout) {
	if l == nil || l.Leaf() {
		return
	}
	pa, pb := l.A.Panes(), l.B.Panes()
	if len(pa) == 0 || len(pb) == 0 {
		return
	}
	ratio := l.Ratio
	a.arrange(s, "split.ratio", func(p *proto.ArrangeParams) { p.Pane, p.Target, p.Ratio = pa[0], pb[0], ratio })
}

func (a *App) paneHeader(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, p *proto.Pane, top, left, right, multi, focused, hovered bool) (dragging bool) {
	pad := float32(16)
	strip, compact := float32(0), false
	if top && left {
		strip, compact = a.stripRoom(c, s, p.ID)
		pad = a.chrome.headerPad + strip
	}
	title := p.PaneName()
	hostOf := a.hostOf(p.ID)
	if p.Host != "" && !hostOf.remote() {
		if o := a.hostNamed(p.Host); o != nil {
			hostOf = o
		} else {
			hostOf = &host{name: p.Host}
		}
	}
	dir := hostOf.shortDir(p.WorkDir())
	showDir := dir != title || hostOf.remote()
	sameGit := false
	if multi && !hostOf.remote() {
		sdir, sbranch := sharedPlace(s)
		if sdir != "" && p.WorkDir() == sdir {
			showDir = false
		}
		sameGit = p.Git != nil && sbranch != "" && branchName(p.Git) == sbranch
	}
	planDir := dir
	if hostOf.remote() {
		planDir = hostOf.name + "\u2003\u2003" + dir
	}
	plan := a.planHeader(c, p, title, planDir, showDir, sameGit, pad, multi, top && right)
	h := ui.Row(c.Key("hdr")).Height(paneHeaderH(top)).Shrink(0).AlignItems(ui.Center).Padding(0, headerEnd, 0, pad).Gap(sp2)
	if c.Modifiers() == ui.Cmd|ui.Shift && !p.Browser() {
		if h.Clicked() {
			sid, pid := s.ID, p.ID
			a.defer_(func() { a.toggleMultifocusPane(a.session(sid), pid) })
		}
	}
	hsid, hpid := s.ID, p.ID
	h.ContextMenu(func(m *ui.Menu) {
		a.accentMenu(m, pal.dark, a.prefs.PaneAccents[hpid], func(v string) { a.setPaneAccent(hpid, v) })
		if ss := a.session(hsid); ss != nil {
			a.accentMenuAs(m, locales.AccentSessionMenu(), pal.dark, ss.Accent, func(v string) { a.setSessionAccent(hsid, v) })
		}
	})
	h.Children(func() {
		if top && left {
			a.sidebarButtons(c, pal, bar, shown, s, strip > 0, compact)
		}
		grip := ui.Row(c.Key("grip")).Gap(sp2).AlignItems(ui.Center).Shrink(0).Height(hControl).Padding(0, sp2).Margin(0, 0, 0, -sp2).Radius(rControl)
		if !plan.sized {
			grip.Shrink(1).MinWidth(min(plan.titleW, titleKeep) + 2*sp2 + 14 + sp2)
		}
		floats := a.floatHere[p.ID] && s.Arrange != nil
		if floats {
			grip.Cursor(ui.CursorMove)
			a.dragFloat(c, "grip", grip, s, p, 0)
		} else if multi {
			grip.Drag(paneDrag{s.ID, p.ID}).Tooltip(locales.PaneDragTip())
			dragging = grip.Dragging()
			switch {
			case dragging:
				grip.Opacity(0)
				a.motion.dragging = p.ID
			case grip.Hovered():
				grip.Background(pal.rowHover).Cursor(ui.CursorGrab)
			}
		}
		grip.Children(func() {
			if col, ok := a.accentColor(pal.dark, a.paneAccent(s, p.ID)); ok {
				ui.Box(c.Key("accent")).Size(3, 14).Radius(1.5).Shrink(0).Background(col)
			}
			a.paneIcon(c, pal, p, 14)
			if plan.noTitle {
				grip.Tooltip(title)
				return
			}
			titleColor := pal.text
			if multi && !focused {
				titleColor = pal.textMuted
			}
			name := oneLine(c, title, fsBody, wMedium).TextColor(titleColor)
			if plan.sized {
				name.Width(plan.titleW).Shrink(0)
			} else {
				name.MinWidth(min(plan.titleW, titleKeep))
			}
			if showDir && plan.folderW > 0 {
				if !hostOf.remote() {
					cut := startCut(c, dir, fsSmall, plan.folderW)
					ui.Box(c.Key("folder")).Width(plan.folderW).Shrink(0).Clip().Children(func() {
						t := ui.Text(c, cut).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
						if cut != dir {
							t.Tooltip(dir)
						}
					})
				} else {
					ui.Row(c.Key("where")).Width(plan.folderW).Shrink(0).MinWidth(0).AlignItems(ui.Center).Clip().Children(func() {
						chip(c, pal, pal.chip, pal.hostColor(hostOf), func() {
							oneLine(c, hostOf.name, fsSmall, wMedium)
						}).Shrink(0.5).MinWidth(0).Margin(0, sp1, 0, 0)
						oneLine(c, dir, fsSmall, 0).TextColor(pal.textMuted)
					})
				}
			}
		})
		if p.Git != nil && plan.git {
			a.gitChip(c, pal, s, p, plan)
		}
		a.paneChips(c, pal, p, multi, plan)
		a.multifocusChip(c, pal, p)
		if s.Zoomed == p.ID && len(s.Panes) > 1 {
			a.zoomChip(c, pal, s, p)
		}
		gap := ui.Box(c.Key("drag")).Grow(1).AlignSelf(ui.Stretch)
		if floats {
			gap.Cursor(ui.CursorMove)
			a.dragFloat(c, "gap", gap, s, p, 0)
		} else if top {
			gap.DragWindow()
		}
		ui.Row(c.Key("buttons")).AlignItems(ui.Center).Shrink(0).Children(func() {
			if top && right && !plan.noShowRight {
				a.showRightButton(c, pal)
			}
		})
		if top && right {
			a.controlsRoom(c, 8)
		}
		if plan.controls {
			show := (hovered || focused && multi) && !dragging
			strip := ui.Row(c.Key("controls-over")).Absolute().Top(0).Bottom(0).Right(headerEnd + a.cornerW(top && right)).AlignItems(ui.Center)
			if !show {
				strip.PassThrough()
			}
			strip.Opacity(strip.Animate("shown", b2f(show), dHoverOut)).Children(func() {
				ui.Row(c.Key("controls-strip")).Radius(rControl).Padding(1).Background(pal.card).Children(func() {
					a.paneControls(c, pal, s, p, show, multi)
				})
			})
		}
	})
	return dragging
}

func (a *App) paneMark(p *proto.Pane) (st proto.Status, unread, mark bool) {
	if p.Status != proto.Idle || p.Unread {
		return p.Status, p.Unread, true
	}
	if a.ck.loaded && !a.hostOf(p.ID).remote() {
		for _, ag := range a.ck.agents {
			if ag.Host == "" && ag.Window == p.ID {
				st, unread = ckStatus(ag, a.ckItemOf(ag))
				return st, unread, true
			}
		}
	}
	return proto.Idle, false, p.Agent != ""
}

func (a *App) paneIcon(c *ui.Context, pal *palette, p *proto.Pane, size float32) {
	if st, unread, mark := a.paneMark(p); mark {
		if h := a.paneHarness(p); h != "" {
			agentTile(c, pal, h, size+2, ckTileDot(pal, st, unread))
			return
		}
		statusIconP(c, pal, st, unread, p.Progress, size)
		return
	}
	ui.Icon(c, programIcon(p)).Size(size, size).TextColor(pal.textFaint)
}

func (a *App) cornerW(corner bool) float32 {
	if !corner {
		return 0
	}
	w := float32(0)
	if !a.rightShown() {
		w += hControl + sp2
	}
	if ownControls && a.win != nil && controlsW() > 0 {
		w += max(controlsW()+6+sp2-a.side.barW, 0)
	}
	return w
}

func (a *App) sidebarButtons(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, strip, compact bool) {
	if shown >= 0.5 {
		return
	}
	ui.Row(c).Absolute().Left(a.chrome.buttonsLeft(bar)).Top(0).Bottom(0).AlignItems(ui.Center).Gap(2).Opacity(1 - 2*shown).Children(func() {
		iconButton(c, "show-sidebar", sidebarIcon, a.tip(locales.SidebarShow(), "sidebar.toggle"), pal, a.toggleSidebar)
		iconButton(c, "new-session-2", plusIcon, a.tip(locales.ActionNewSession(), "session.new"), pal, func() { a.newSession("") })
		if strip {
			a.workspaceStrip(c, pal, s, compact)
		}
	})
}

func (a *App) stripRoom(c *ui.Context, s *proto.Session, pane string) (room float32, compact bool) {
	if a.chrome.shown >= 1 {
		return 0, false
	}
	card, ok := a.motion.width[pane]
	if !ok {
		card = a.paneRef("card-" + pane).Bounds(c).W
	}
	w, compact := a.wsStripW(c, s, card)
	return float32(math.Round(float64(w * (1 - a.chrome.shown)))), compact
}

func (a *App) paneControls(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, show, multi bool) {
	ctl := ui.Row(c.Key("controls")).Gap(0).AlignItems(ui.Center).Shrink(0)
	if !show {
		ctl.Invisible()
	}
	ctl.Opacity(ctl.Animate("shown", b2f(show), dHoverOut)).Children(func() {
		iconButton(c, "split-r", splitRightIcon, a.tip(locales.ActionSplitRight(), "pane.split.right"), pal, func() { a.splitPane(s, p.ID, "right") })
		iconButton(c, "split-d", splitDownIcon, a.tip(locales.ActionSplitDown(), "pane.split.down"), pal, func() { a.splitPane(s, p.ID, "down") })
		if multi {
			sid, pid := s.ID, p.ID
			zoom := func() { a.defer_(func() { a.zoomPane(a.session(sid), pid) }) }
			if s.Zoomed == p.ID {
				iconButton(c, "zoom", unzoomIcon, a.tip(locales.PaneShowAll(), "pane.zoom"), pal, zoom)
			} else {
				iconButton(c, "zoom", zoomIcon, a.tip(locales.ActionZoomPane(), "pane.zoom"), pal, zoom)
			}
			iconButton(c, "close", closeIcon, a.tip(locales.PaneClose(), "pane.close"), pal, func() { a.defer_(func() { a.closePane(a.session(sid), pid, true) }) })
		}
	})
}

func (a *App) paneChips(c *ui.Context, pal *palette, p *proto.Pane, multi bool, plan headerPlan) {
	if plan.state {
		a.stateChip(c, pal, p, multi, plan)
	}
	if plan.process {
		pc := chip(c, pal, pal.chip, pal.textMuted, func() {
			oneLine(c, p.Process, fsSmall, 0)
		}).Shrink(0).Tooltip(locales.PaneForegroundTip())
		if plan.sized {
			pc.MaxWidth(plan.processW)
		}
	}
}

func (a *App) zoomChip(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane) {
	b := ui.ButtonBase(c.Key("zoomed")).Height(hChip).Padding(0, 7).Gap(5).Radius(rRow).AlignItems(ui.Center).Shrink(0).
		Label(locales.PaneZoomedEnd()).Tooltip(a.tip(locales.PaneZoomedEnd(), "pane.zoom"))
	bg := pal.accent.Alpha(0.14)
	if b.Hovered() {
		bg = pal.accent.Alpha(0.22)
	}
	b.Background(bg).TextColor(pal.accentText).Children(func() {
		ui.Icon(c, unzoomIcon).Size(12, 12)
		oneLine(c, locales.PaneZoomedHides(len(s.Panes)-1), fsSmall, wMedium)
	})
	if b.Clicked() {
		sid, pid := s.ID, p.ID
		a.defer_(func() { a.zoomPane(a.session(sid), pid) })
	}
}

func (a *App) stateChip(c *ui.Context, pal *palette, p *proto.Pane, multi bool, plan headerPlan) {
	msg, weight := stateText(p)
	if msg == "" {
		return
	}
	bg, fg := ui.Transparent, pal.textFaint
	switch p.Status {
	case proto.Waiting:
		fg = pal.attnText
	case proto.Failed, proto.Exited:
		fg = pal.dangerText
	case proto.Working:
		msg = ago(p.Since, c.Now())
		if p.Progress >= 0 {
			msg = itoa(p.Progress) + "%"
		}
		if p.Message != "" {
			msg = p.Message + " · " + msg
		}
	}
	width := plan.stateW
	exitedClose := p.Status == proto.Exited && !multi
	if exitedClose {
		width -= sp2 + hControl
	}
	ch := chip(c, pal, bg, fg, func() {
		if verb, rest := paneNeedWords(p); p.Status == proto.Waiting && verb != "" {
			oneLine(c, verb, fsSmall, wMedium).Shrink(0)
			if rest != "" {
				oneLine(c, rest, fsSmall, wRegular).TextColor(pal.textFaint)
			}
			return
		}
		t := oneLine(c, msg, fsSmall, weight)
		if p.Status == proto.Working {
			t.FontFeatures("tnum")
		}
	}).MaxWidth(320)
	if plan.sized {
		ch.Shrink(0).MaxWidth(width)
	} else {
		ch.Shrink(1).MinWidth(0)
	}
	if exitedClose {
		id := p.ID
		iconButton(c, "close-"+id, closeIcon, locales.PaneClose(), pal, func() {
			a.defer_(func() { a.closePane(a.sessionOfPane(id), id, false) })
		})
	}
}

type headerPlan struct {
	sized                                     bool
	titleW, folderW, gitW, stateW, processW   float32
	state, git, gitCompact, process, controls bool
	noTitle                                   bool
	noShowRight                               bool
}

const headerEnd = 12

const paneHeadH = 38

func paneHeaderH(top bool) float32 {
	if top {
		return headerH
	}
	return paneHeadH
}

func (a *App) paneHarness(p *proto.Pane) string {
	if a.ck.loaded && !a.hostOf(p.ID).remote() {
		for _, ag := range a.ck.agents {
			if ag.Host == "" && ag.Window == p.ID {
				return ag.Harness
			}
		}
	}
	return p.Agent
}

func sharedPlace(s *proto.Session) (dir, branch string) {
	dirs, branches := map[string]int{}, map[string]int{}
	bestD, bestB := 1, 1
	for i := range s.Panes {
		p := &s.Panes[i]
		if p.Browser() || p.Host != "" {
			continue
		}
		if d := p.WorkDir(); d != "" {
			if dirs[d]++; dirs[d] > bestD {
				dir, bestD = d, dirs[d]
			}
		}
		if p.Git != nil {
			if b := branchName(p.Git); b != "" {
				if branches[b]++; branches[b] > bestB {
					branch, bestB = b, branches[b]
				}
			}
		}
	}
	return dir, branch
}

const titleLeast = 28

const chipPad = 2 * 7

func sixChars(c *ui.Context, s string, size float32, weight int) float32 {
	s = flat(s)
	r := []rune(s)
	if len(r) <= 6 {
		return natural(c, s, size, weight)
	}
	return min(natural(c, s, size, weight), natural(c, string(r[:6])+"…", size, weight))
}

func paneNeedWords(p *proto.Pane) (verb, rest string) {
	if p.Status != proto.Waiting || p.Message == "" {
		return "", ""
	}
	tool, target, ok := ckAsk(p.Message)
	if !ok {
		return "", ""
	}
	dir := p.ProcessDir
	if dir == "" {
		dir = p.Dir
	}
	return locales.CockpitAllowTool(tool), ckShortTarget(tool, target, dir)
}

func stateText(p *proto.Pane) (string, int) {
	switch p.Status {
	case proto.Waiting:
		if verb, rest := paneNeedWords(p); verb != "" {
			return strings.TrimSpace(verb + " " + rest), wMedium
		}
		msg := p.Message
		if msg == "" {
			msg = map[string]string{"permission": locales.PaneNeedsPermission(), "question": locales.PaneHasQuestion(), "auth": locales.PaneNeedsSignIn()}[p.Kind]
		}
		if msg == "" {
			msg = locales.StatusNeedsYou()
		}
		return msg, wMedium
	case proto.Working:
		label := "59m"
		if p.Progress >= 0 {
			label = "100%"
		}
		if p.Message != "" {
			label = p.Message + " · " + label
		}
		return label, wRegular
	case proto.Failed:
		if p.Message == "" {
			return locales.StatusFailed(), wMedium
		}
		return p.Message, wMedium
	case proto.Exited:
		return locales.PaneExited(itoa(p.ExitCode)), wMedium
	case proto.Idle:
		return p.Message, wRegular
	}
	return "", 0
}

func (a *App) gitWidths(c *ui.Context, g *proto.GitInfo) (full, least, compact float32) {
	box := float32(2*8 + 12 + 5)
	counts := float32(0)
	if g.Added > 0 {
		counts += natural(c, "+"+itoa(g.Added), fsSmall, 0)
	}
	if g.Removed > 0 {
		if counts > 0 {
			counts += 5
		}
		counts += natural(c, "−"+itoa(g.Removed), fsSmall, 0)
	}
	if counts > 0 {
		counts += 5
	}
	extra := counts
	if st := gitState(g.State); st != "" {
		extra += 5 + natural(c, st, fsSmall, 0)
	}
	name := branchName(g)
	full = box + min(natural(c, name, fsSmall, 0), 180) + extra
	least = box + sixChars(c, name, fsSmall, 0) + extra
	compact = 0
	if g.Files > 0 && counts > 0 {
		compact = box + counts - 5
	}
	return full, least, compact
}

func (a *App) planHeader(c *ui.Context, p *proto.Pane, title, dir string, showDir, sameGit bool, pad float32, multi, corner bool) headerPlan {
	titleN := natural(c, title, fsBody, wSemibold)
	folderN := float32(0)
	if showDir {
		folderN = natural(c, dir, fsSmall, 0) + 1
	}
	msg, weight := stateText(p)
	stateCap := float32(240)
	if p.Status == proto.Waiting {
		stateCap = 320
	}
	stateN, stateMin := float32(0), float32(0)
	if msg != "" {
		stateN = min(chipPad+natural(c, msg, fsSmall, weight)+1, stateCap)
		stateMin = min(stateN, max(80, chipPad+sixChars(c, msg, fsSmall, weight)))
	}
	exitedClose := p.Status == proto.Exited && !multi
	if exitedClose {
		stateN += sp2 + hControl
		stateMin += sp2 + hControl
	}
	process := p.Process != "" && p.Status != proto.Exited && !strings.EqualFold(p.Process, title)
	processN := float32(0)
	if process {
		processN = chipPad + natural(c, p.Process, fsSmall, 0) + 1
	}
	gitN, gitMin, gitCompact := float32(0), float32(0), float32(0)
	if p.Git != nil {
		gitN, gitMin, gitCompact = a.gitWidths(c, p.Git)
		if sameGit {
			gitN, gitMin = gitCompact, gitCompact
		}
	}

	w, ok := a.motion.width[p.ID]
	if !ok {
		w = a.paneRef("card-" + p.ID).Bounds(c).W
	}
	if w <= 0 {
		c.AnimationFrame()
		return headerPlan{titleW: titleN, folderW: folderN, gitW: gitN, stateW: stateN, processW: processN,
			state: msg != "", git: gitN > 0, gitCompact: sameGit, process: process, controls: true}
	}
	plan := headerPlan{sized: true}
	room := w - pad - headerEnd - (14 + sp2 + sp2) - 2*sp2
	plan.controls = w >= 260
	room -= a.cornerW(corner)
	if corner && room < 0 && !a.rightShown() {
		plan.noShowRight = true
		room += hControl + sp2
	}
	titleMin := min(titleN, titleKeep, max(room, 0))
	if w < 120 || titleMin < min(titleN, titleLeast) {
		plan.noTitle = true
		titleMin = 0
	}
	room -= titleMin
	plan.titleW = titleMin
	take := func(least float32) bool {
		if least > 0 && least+sp2 <= room {
			room -= least + sp2
			return true
		}
		return false
	}
	if plan.state = take(stateMin); plan.state {
		plan.stateW = stateMin
	}
	if gitN > 0 && w >= 320 {
		if plan.git = take(gitMin); plan.git {
			plan.gitW, plan.gitCompact = gitMin, sameGit
		} else if plan.git = take(gitCompact); plan.git {
			plan.gitW, plan.gitCompact = gitCompact, true
		}
	}
	if plan.process = process && take(processN); plan.process {
		plan.processW = processN
	}
	if showDir && take(min(48, folderN)) {
		plan.folderW = min(48, folderN)
	}
	grow := func(cur *float32, want float32) {
		if more := min(want-*cur, room); more > 0 {
			*cur += more
			room -= more
		}
	}
	if !plan.noTitle {
		grow(&plan.titleW, titleN)
	}
	if plan.state {
		grow(&plan.stateW, stateN)
	}
	if plan.git && !plan.gitCompact {
		grow(&plan.gitW, gitN)
	}
	if plan.folderW > 0 {
		grow(&plan.folderW, folderN)
	}
	return plan
}

func (a *App) paneTerminal(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane) {
	e := a.terms[p.ID]
	if e == nil {
		a.ensureTerm(p.ID)
		e = a.terms[p.ID]
	}
	ui.Box(c.Key("body")).Grow(1).MinHeight(0).Children(func() {
		switch {
		case e != nil && e.term != nil && a.copyFor(p.ID) != nil:
			a.copyView(c, pal, a.copyFor(p.ID))
		case e != nil && e.term != nil:
			if auditPane != nil {
				auditPane(p.ID, "live", e.term)
			}
			ref := a.paneRef(p.ID)
			terminal.View(c.Key("term"), e.term).Fill().Bind(ref).Children(func() { a.gestureLayer(c, s, p, e) })
			if a.labelsShown() {
				a.paneLabel(c, pal, s, p.ID)
			}
			if link, isPath, at := e.term.HoveredLink(); isPath {
				a.imagePeek(p.ID, link, at, ref.Bounds(c))
			}
			if ref.Focused(c) {
				a.focusNow = p.ID
			}
			if a.wantFocus == p.ID {
				ref.Focus()
				a.wantFocus = ""
			} else if ref.Focused(c) && a.focusPrev != p.ID && a.focusOf(s) != p.ID && s.PaneByID(a.wantFocus) == nil && !a.ownerAsked(p.ID) {
				a.setFocus(s, p.ID)
			}
			if a.find.pane == p.ID {
				a.findBar(c, pal, p, e.term)
			}
			a.linkBadge(c, pal, p.ID, e)
		case e == nil && a.hostOf(p.ID).remote() && a.hostOf(p.ID).conn != connReady:
			a.pendingInput(c, p.ID)
			h := a.hostOf(p.ID)
			switch {
			case h.conn == connConnecting || h.busy != "":
				ui.Column(c).Fill().Center().Gap(10).Children(func() {
					ui.Spinner(c)
					ui.Text(c, locales.HostReconnectingTo(h.name)).FontSize(fsSmall).TextColor(pal.textFaint)
				})
			default:
				a.message(c, pal, a.hostProblem(h), h.err, locales.CommonTryAgain(), func() { a.reconnectHost(h) })
			}
		case e != nil && e.err != "":
			a.message(c, pal, locales.PaneCantShow(), e.err, locales.CommonTryAgain(), func() {
				a.dropTerm(p.ID)
				a.ensureTerm(p.ID)
			})
		default:
			if auditPane != nil {
				auditPane(p.ID, "blank", nil)
			}
			a.pendingInput(c, p.ID)
			if e != nil && time.Since(e.started) > 250*time.Millisecond {
				ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c).Label(locales.PaneAttaching()) })
			} else {
				c.After(260 * time.Millisecond)
			}
		}
	})
}

func (a *App) linkBadge(c *ui.Context, pal *palette, id string, e *termEntry) {
	h := a.hostOf(id)
	if !h.remote() || e.stream == nil {
		return
	}
	lost := e.stream.Lost()
	if !lost && h.conn == connReady {
		return
	}
	ui.Box(c.Key("lost-veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Background(pal.veil)
	label := locales.HostPaneReconnecting(h.name)
	if !lost && h.conn == connFailed {
		label = locales.HostPaneWaiting(h.name)
	}
	ui.Row(c.Key("lost")).Absolute().Top(8).Right(12).Height(28).Padding(0, 10, 0, 8).Gap(7).AlignItems(ui.Center).
		Radius(14).Background(pal.popover).Border(1, pal.edgeHigh).Label(label).Children(func() {
		if lost || h.conn == connConnecting {
			ui.Spinner(c).Size(12, 12)
		} else {
			ui.Box(c).Size(7, 7).Radius(3.5).Background(a.hostDotColor(pal, h))
		}
		ui.Text(c, label).FontSize(12).TextColor(pal.textMuted).SingleLine()
	})
}

func (a *App) splitPane(s *proto.Session, at, direction string) {
	if s == nil {
		return
	}
	if at == "" && a.splitting[s.ID] {
		sid := s.ID
		a.splitQueue[sid] = append(a.splitQueue[sid], func() { a.splitPane(a.session(sid), "", direction) })
		return
	}
	if at == "" {
		at = a.focusOf(s)
	}
	if at == "" {
		a.split(s, proto.CreateParams{Split: s.ID, Direction: direction, Dir: s.WorkDir()})
		return
	}
	a.split(s, proto.CreateParams{Split: at, Direction: direction})
}

func splitGrid(box ui.Rect, cols, rows int, down bool) (int, int) {
	if cols > 0 {
		cols = max(cols, shownPaneCols)
	}
	if box.W <= 0 || box.H <= 0 || cols <= 0 || rows <= 0 {
		if down {
			return cols, max(rows/2, 4)
		}
		return max(cols/2, shownPaneCols), rows
	}
	padX, padY := float32(2*termPadX), float32(2*termPadY)
	cellW := (box.W - padX) / float32(cols)
	cellH := (box.H - headerH - padY) / float32(rows)
	if down {
		h := (box.H-paneGap)/2 - headerH - padY
		return cols, max(int(h/cellH), 4)
	}
	w := (box.W-paneGap)/2 - padX
	return max(int(w/cellW), shownPaneCols), rows
}

func (a *App) split(s *proto.Session, p proto.CreateParams) {
	if s == nil {
		return
	}
	h := a.hostOf(s.ID)
	if pane := s.PaneByID(p.Split); pane != nil && !pane.Browser() {
		cols, rows := pane.Cols, pane.Rows
		if t := a.termFor(pane.ID); t != nil {
			if c, r := t.Size(); c > 0 && r > 0 {
				cols, rows = c, r
			}
		}
		down := p.Direction == "down" || p.Direction == "up"
		fitsDown, fitsRight := rows/2 >= minPaneRows, cols/2 >= minPaneCols
		fits := down && fitsDown || !down && fitsRight
		if p.Direction == "" {
			if d, ok := h.autoSplitDown(s.ID, pane.ID); ok {
				down = d
				fits = down && fitsDown || !down && fitsRight
			} else {
				fits = fitsDown || fitsRight
			}
		}
		if cols > 0 && rows > 0 && !fits {
			a.toast(locales.ToastPaneTooSmall())
			return
		}
		p.Cols, p.Rows = splitGrid(a.cardBox[pane.ID], cols, rows, down)
	}
	a.closeViewThen(s, func() {
		if current := a.session(s.ID); current != nil {
			a.createSplit(current, p)
		}
	})
}

func (a *App) createSplit(s *proto.Session, p proto.CreateParams) {
	h := a.hostOf(s.ID)
	cl := h.cl
	if cl == nil {
		return
	}
	if a.splitting == nil {
		a.splitting, a.splitQueue = map[string]bool{}, map[string][]func(){}
	}
	sid := s.ID
	a.splitting[sid] = true
	a.guessSplit(s, p)
	go func() {
		var ns proto.Session
		err := cl.Call("split", p, &ns)
		a.update(func() {
			a.splitting[sid] = false
			delete(a.guesses, sid)
			if q := a.splitQueue[sid]; len(q) > 0 {
				a.splitQueue[sid] = q[1:]
				defer q[0]()
			}
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.replaceSession(h, ns)
			if cur := a.session(ns.ID); cur != nil {
				if a.focus == nil {
					a.focus = map[string]string{}
				}
				a.focus[ns.ID] = ns.Focus
				a.ensureTerm(ns.Focus)
				a.touch(ns.Focus)
				if !a.isBrowser(ns.Focus) {
					a.paneRef(ns.Focus).Focus()
					a.wantFocus = ns.Focus
				}
			}
		})
	}()
}

func (a *App) replaceSession(h *host, ns proto.Session) {
	a.own(h, ns)
	for i := range a.st.Sessions {
		if a.st.Sessions[i].ID == ns.ID {
			a.st.Sessions[i] = ns
			return
		}
	}
	a.addPending(h, ns)
}

func (a *App) closePane(s *proto.Session, pane string, ask bool) {
	if s == nil {
		return
	}
	if len(s.Panes) == 0 {
		return
	}
	if len(s.Panes) == 1 && !otherWorkspacePanes(s) {
		a.closeSession(s.ID, ask)
		return
	}
	p := s.PaneByID(pane)
	if p == nil {
		return
	}
	if ask && a.set.ConfirmClose && p.Status != proto.Exited && p.Running {
		sid := s.ID
		a.confirm = &confirmation{
			open:    true,
			title:   locales.ConfirmClosePaneTitle(),
			detail:  locales.ConfirmClosePaneDetail(p.Process),
			action:  locales.PaneClose(),
			destroy: true,
			run: func() {
				if s := a.session(sid); s != nil {
					a.closePane(s, pane, false)
				}
			},
		}
		return
	}
	if a.focusOf(s) == pane && s.Layout != nil {
		for _, dir := range []string{"left", "up", "right", "down"} {
			if n := s.Layout.Neighbor(pane, dir); n != "" {
				a.focus[s.ID] = n
				break
			}
		}
	}
	s.Layout = s.Layout.Remove(pane)
	if s.Layout.Leaf() {
		s.Layout = nil
	}
	if s.Zoomed == pane {
		s.Zoomed = ""
	}
	for i := range s.Panes {
		if s.Panes[i].ID == pane {
			s.Panes = append(s.Panes[:i], s.Panes[i+1:]...)
			break
		}
	}
	a.paneGoes(pane, true)
	a.dropTerm(pane)
	a.dropWeb(pane)
	a.call(pane, "pane.close", proto.IDParams{ID: pane}, nil)
	a.defer_(a.focusTerminal)
}

func (a *App) zoomPane(s *proto.Session, pane string) {
	if s == nil || len(s.Panes) < 2 {
		return
	}
	if pane == "" {
		pane = a.focusOf(s)
	}
	if s.Zoomed == pane {
		s.Zoomed = ""
	} else {
		s.Zoomed = pane
		a.setFocus(s, pane)
	}
	a.call(s.ID, "zoom", proto.FocusParams{Session: s.ID, Pane: pane}, nil)
	a.paneRef(pane).Focus()
}

func (a *App) focusDirection(dir string) {
	s := a.session(a.selected)
	if s == nil || s.Zoomed != "" {
		return
	}
	n := ""
	switch {
	case s.Arrange != nil:
		n = arrangedNeighbour(s, a.focusOf(s), dir)
		if n == "" && s.Layout != nil {
			n = s.Layout.Neighbor(a.focusOf(s), dir)
		}
	case s.Layout != nil:
		n = s.Layout.Neighbor(a.focusOf(s), dir)
	}
	if n != "" {
		a.setFocus(s, n)
		a.paneRef(n).Focus()
	}
}

func (a *App) cyclePane(d int) {
	s := a.session(a.selected)
	if s == nil || len(s.Panes) < 2 {
		return
	}
	order := paneOrder(s)
	i := 0
	for j, id := range order {
		if id == a.focusOf(s) {
			i = j
		}
	}
	n := order[(i+d+len(order))%len(order)]
	a.setFocus(s, n)
	a.paneRef(n).Focus()
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func (a *App) defer_(fn func()) { a.later = append(a.later, fn) }

func chip(c *ui.Context, pal *palette, bg, fg ui.Color, fn func()) ui.Element {
	return ui.Row(c).Height(hChip).Padding(0, 7).Gap(5).Radius(rRow).AlignItems(ui.Center).MinWidth(0).Shrink(1).MaxWidth(240).
		Background(bg).TextColor(fg).Children(fn)
}

func (a *App) closeFocused() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	if a.side.focused && a.viewOf(s) != nil {
		a.closeView(s)
		return
	}
	a.closePane(s, a.focusOf(s), true)
}

func otherWorkspacePanes(s *proto.Session) bool {
	for _, w := range s.Workspaces {
		if w.N != s.Workspace && w.Panes > 0 {
			return true
		}
	}
	return false
}

func (a *App) emptyWorkspace(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session) {
	card := paned(ui.Column(c.Key("ws-empty")).Grow(1).MinHeight(0).Radius(rPane).Background(pal.card), pal).Clip().Bind(a.paneRef("card-ws-empty"))
	card.Children(func() {
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			emptyBlock(c, pal, terminalIcon, locales.WorkspaceEmptyTitle(s.Workspace), locales.WorkspaceEmptyDetail(), false, func() {
				if button(c, "ws-empty-new", locales.WorkspaceNewPane(), a.keys("pane.new"), true, pal) {
					a.splitPane(s, "", "")
				}
			})
		})
	})
}

func (h *host) autoSplitDown(sid, pane string) (down, ok bool) {
	if h == nil || h.cl == nil {
		return false, false
	}
	return h.cl.AutoSplitDown(sid, pane)
}

const (
	minPaneCols = client.MinPaneCols
	minPaneRows = client.MinPaneRows
)

type cellSize struct {
	w, h  float32
	key   ui.Font
	line  float32
	scale float32
}

func (a *App) fontCell(size, scale float32) (float32, float32) {
	f := ui.Font{Family: a.termFamily(), Size: size, Weight: a.set.FontWeight}
	if strings.TrimSpace(f.Family) == "" {
		f.Family = "monospace"
	}
	if f.Size <= 0 {
		f.Size = 13
	}
	if f.Weight <= 0 {
		f.Weight = 400
	}
	f.Weight = min(max(f.Weight, 100), 900)
	line := a.set.LineHeight
	if line <= 0 {
		line = 1
	}
	if scale <= 0 {
		scale = 1
	}
	if a.cell.key == f && a.cell.line == line && a.cell.scale == scale {
		return a.cell.w, a.cell.h
	}
	adv := float32(0)
	for _, g := range ui.Shape(asciiPrintable, f) {
		adv = max(adv, g.Advance)
	}
	m := f.Metrics()
	cw := float32(max(math.Ceil(float64(adv*scale-0.05)), 1)) / scale
	ch := float32(max(math.Ceil(float64((m.Ascent+m.Descent+m.LineGap)*line*scale-0.05)), 1)) / scale
	a.cell = cellSize{w: cw, h: ch, key: f, line: line, scale: scale}
	return cw, ch
}

const asciiPrintable = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"

func (a *App) displayScale() float32 {
	if a.paintScale > 0 {
		return a.paintScale
	}
	if a.screenScale == 0 {
		a.screenScale = 1
		x, y := a.win.Position()
		for i, d := range mygo.Screen.Displays() {
			b := d.Bounds
			if i == 0 || x >= b.X && x < b.X+b.Width && y >= b.Y && y < b.Y+b.Height {
				a.screenScale = float32(d.ScaleFactor)
			}
		}
	}
	return a.screenScale
}

func (a *App) reportGrid(c *ui.Context, h *host, area ui.Rect) {
	if area.W <= 0 || area.H <= 0 || h == nil {
		return
	}
	cw, ch := a.fontCell(a.set.FontSize*c.Zoom(), a.displayScale())
	g := [2]int{int(area.W / cw), int(area.H / ch)}
	a.gridSeen = g
	if g == a.grid || h.cl == nil {
		return
	}
	a.sendGrid(h, g)
}

func (a *App) sendGrid(h *host, g [2]int) {
	if g == ([2]int{}) {
		g = a.gridSeen
	}
	if g == ([2]int{}) || h.cl == nil {
		return
	}
	a.grid = g
	a.callOn(h, "grid", proto.GridParams{Cols: g[0], Rows: g[1]}, func(err error) {
		if err != nil && a.grid == g {
			a.grid = [2]int{}
		}
	})
}

func (a *App) paneLabel(c *ui.Context, pal *palette, s *proto.Session, id string) {
	n := -1
	for i := range s.Panes {
		if s.Panes[i].ID == id {
			n = (i + 1) % 10
		}
	}
	if n < 0 || len(s.Panes) > 10 {
		return
	}
	ui.Box(c.Key("label")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Children(func() {
		ui.Text(c, strconv.Itoa(n)).FontSize(64).FontWeight(700).TextColor(pal.accentInk).
			Padding(4, 28).Radius(18).Background(pal.accentFill)
	})
}
