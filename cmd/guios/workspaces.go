package main

import (
	"slices"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const holdMax = 800 * time.Millisecond

type wsHold struct {
	s     proto.Session
	since time.Time
}

func (a *App) snapshotSessions() map[string]proto.Session {
	out := make(map[string]proto.Session, len(a.st.Sessions))
	for _, s := range a.st.Sessions {
		if s.ID != a.selected {
			continue
		}
		c := s
		c.Panes = slices.Clone(s.Panes)
		c.Layout = s.Layout.Clone()
		out[s.ID] = c
	}
	return out
}

func (a *App) holdSwitches(before map[string]proto.Session) {
	for _, s := range a.st.Sessions {
		old, ok := before[s.ID]
		if !ok || old.Workspace == 0 || old.Workspace == s.Workspace {
			continue
		}
		if a.holds == nil {
			a.holds = map[string]*wsHold{}
		}
		if _, held := a.holds[s.ID]; !held {
			a.holds[s.ID] = &wsHold{s: old, since: time.Now()}
		}
		a.switchLanded(s.ID)
		a.leaveWorkspace(old)
		a.startSlide(old, s.Workspace)
		for _, id := range shownPanes(&s) {
			a.ensureTerm(id)
		}
	}
}

func (a *App) heldPanes(live map[string]bool) {
	for _, h := range a.holds {
		for _, p := range h.s.Panes {
			live[p.ID] = true
		}
	}
	for _, sl := range a.slides {
		for _, p := range sl.from.Panes {
			live[p.ID] = true
		}
	}
	for k, l := range a.wsLeft {
		if l.s.ID != a.selected {
			delete(a.wsLeft, k)
			continue
		}
		for _, p := range l.s.Panes {
			live[p.ID] = true
		}
	}
	if s := a.session(a.selected); s != nil {
		for _, p := range s.Scratch {
			live[p.ID] = true
		}
	}
}

func (a *App) shownSession(c *ui.Context, s *proto.Session) *proto.Session {
	h := a.holds[s.ID]
	if h == nil {
		return s
	}
	ready := true
	for _, id := range shownPanes(s) {
		a.ensureTerm(id)
		if e := a.terms[id]; e == nil || e.term == nil && e.err == "" {
			ready = false
		}
	}
	waited := time.Since(h.since)
	if ready || waited >= holdMax || h.s.Workspace == s.Workspace {
		delete(a.holds, s.ID)
		a.defer_(a.focusTerminal)
		return s
	}
	c.After(holdMax - waited)
	return &h.s
}

func (a *App) showWorkspace(s *proto.Session, n int) {
	if s == nil || n < 1 || n > 9 || n == s.Workspace {
		return
	}
	a.slideNow(s, n)
	a.switchStarted(s.ID)
	a.call(s.ID, "workspace", proto.WorkspaceParams{Session: s.ID, Workspace: n}, nil)
}

func (a *App) stepWorkspace(s *proto.Session, d int) {
	if s == nil || len(s.Workspaces) < 2 {
		return
	}
	i := slices.IndexFunc(s.Workspaces, func(w proto.Workspace) bool { return w.N == s.Workspace })
	if i < 0 {
		return
	}
	i = (i + d + len(s.Workspaces)) % len(s.Workspaces)
	a.showWorkspace(s, s.Workspaces[i].N)
}

func (a *App) newWorkspace(s *proto.Session) {
	if n := freeWorkspace(s); n > 0 {
		a.showWorkspace(s, n)
	}
}

func freeWorkspace(s *proto.Session) int {
	for n := 1; n <= 9; n++ {
		if !slices.ContainsFunc(s.Workspaces, func(w proto.Workspace) bool { return w.N == n && w.Panes > 0 }) && n != s.Workspace {
			return n
		}
	}
	return 0
}

func (a *App) movePaneTo(s *proto.Session, pane string, n int) {
	if s == nil || n < 1 || n > 9 || n == s.Workspace {
		return
	}
	if pane == "" {
		pane = a.focusOf(s)
	}
	if pane == "" {
		return
	}
	a.call(s.ID, "workspace", proto.WorkspaceParams{Session: s.ID, Pane: pane, Workspace: n}, nil)
}

func workspaceName(w proto.Workspace) string {
	if w.Name != "" {
		return w.Name
	}
	return strconv.Itoa(w.N)
}

const stageBarH = 44

func (a *App) stageBar(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session) {
	h := a.hostOf(s.ID)
	ui.Row(c.Key("stage-bar")).Height(stageBarH).Shrink(0).AlignItems(ui.Center).Gap(sp2).Padding(0, 0, 0, a.chrome.headerPad).DragWindow().Children(func() {
		if shown < 0.5 {
			a.sidebarButtons(c, pal, bar, shown, s, false, false)
		}
		// Reserve the controls first. Long workspace names can scroll without
		// pushing the panel button into the window controls.
		room := max(0, a.side.rowW-a.chrome.headerPad-a.cornerW(true)-2*sp2)
		tabs := float32(12)
		for _, ws := range s.Workspaces {
			tabs += 16 + min(96, natural(c, workspaceName(ws), fsSmall, wSemibold)) + 5 + 6 + 2
			if ws.Minimized > 0 {
				tabs += 5 + natural(c, "−"+strconv.Itoa(ws.Minimized), fsSmall, 0)
			}
		}
		if freeWorkspace(s) > 0 {
			tabs += 28
		}
		title := a.railTitle(s, false)
		machine := machineName(h)
		branch := ""
		if g := sessionGit(s); g != nil {
			branch = branchName(g)
		}
		need := min(titleKeep, natural(c, title, fsTitle, wSemibold)) + sp2 + natural(c, machine, fsBody, 0)
		if branch != "" {
			need += sp2 + 21 + natural(c, branch, fsBody, 0)
		}
		ui.Row(c.Key("stage-title")).Grow(1).Basis(0).MinWidth(0).ClipX().AlignItems(ui.Center).Gap(sp2).Children(func() {
			if room-tabs < titleLeast {
				return
			}
			oneLine(c, title, fsTitle, wSemibold).TextColor(pal.text).MaxWidth(280)
			if room-tabs < need {
				return
			}
			ui.Text(c, machine).FontSize(fsBody).TextColor(pal.textFaint).SingleLine().Shrink(0)
			if branch != "" {
				ui.Row(c.Key("stage-branch")).Gap(5).AlignItems(ui.Center).Shrink(0).Margin(0, 0, 0, 4).Children(func() {
					ui.Icon(c, branchIcon).Size(12, 12).TextColor(pal.textFaint)
					oneLine(c, branch, fsBody, 0).TextColor(pal.textFaint)
				})
			}
		})
		a.workspaceTabs(c, pal, s, room)
		a.showRightButton(c, pal)
		a.controlsRoom(c, 0)
	})
}

func (a *App) workspaceTabs(c *ui.Context, pal *palette, s *proto.Session, room float32) {
	if len(s.Workspaces) == 0 {
		return
	}
	ui.ScrollHorizontal(c.Key("ws-tabs")).MaxWidth(max(0, room-6)).Height(30).Padding(0, 3).Gap(2).Radius(rControl).Background(pal.chip).AlignItems(ui.Center).Shrink(0).Margin(0, 6, 0, 0).Children(func() {
		for _, w := range s.Workspaces {
			a.workspacePill(c, pal, s, w)
		}
		if freeWorkspace(s) > 0 {
			a.newWorkspaceButton(c, pal, s)
		}
	})
}

func (a *App) newWorkspaceButton(c *ui.Context, pal *palette, s *proto.Session) {
	sid := s.ID
	b := ui.ButtonBase(c.Key("ws-new")).Size(26, 24).Radius(rRow).Center().TextColor(pal.textFaint).Label(locales.WorkspaceNew())
	pointerTooltip(c, b, "ws-new-tip", locales.WorkspaceNewTip())
	if d, ok := ui.DragOver[paneDrag](b); ok && d.session == sid {
		b.Background(pal.rowSelected).Border(1, pal.accent).TextColor(pal.text)
	} else if b.Hovered() {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	if d, ok := ui.Drop[paneDrag](b); ok && d.session == sid {
		pane := d.pane
		a.defer_(func() {
			if s := a.session(sid); s != nil {
				a.movePaneTo(s, pane, freeWorkspace(s))
			}
		})
	}
	b.Children(func() { ui.Icon(c, plusIcon).Size(12, 12) })
	if b.Clicked() {
		a.defer_(func() { a.newWorkspace(a.session(sid)) })
	}
}

func (a *App) workspacePill(c *ui.Context, pal *palette, s *proto.Session, w proto.Workspace) {
	cur := w.N == s.Workspace
	sid, n := s.ID, w.N
	pill := ui.Row(c.Key("ws-"+strconv.Itoa(w.N))).Shrink(0).Height(24).MinWidth(28).Padding(0, 8).Gap(5).Radius(rRow).AlignItems(ui.Center).Justify(ui.Center)
	over := false
	if d, ok := ui.DragOver[paneDrag](pill); ok && d.session == sid && !cur {
		over = true
	}
	if d, ok := ui.Drop[paneDrag](pill); ok && d.session == sid && !cur {
		pane := d.pane
		a.defer_(func() { a.movePaneTo(a.session(sid), pane, n) })
	}
	bg := ui.Transparent
	fg := pal.textMuted
	switch {
	case over:
		bg, fg = pal.rowSelected, pal.text
	case cur:
		bg, fg = pal.raised, pal.text
	case pill.Hovered():
		bg, fg = pal.rowHover, pal.text
	}
	pill.Background(pill.AnimateColor("bg", bg, ui.Animation{Duration: dHoverOut}))
	if over {
		pill.Border(1, pal.accent)
	}
	tip := locales.WorkspaceTip(w.Panes, workspaceName(w))
	if w.Minimized > 0 {
		tip += " · " + locales.WorkspaceMinimized(strconv.Itoa(w.Minimized))
	}
	pointerTooltip(c, pill, "ws-tip-"+strconv.Itoa(w.N), tip)
	if pill.Clicked() && !cur {
		a.defer_(func() {
			if s := a.session(sid); s != nil {
				if a.selected != sid {
					a.selectSession(sid)
				}
				a.showWorkspace(s, n)
			}
		})
	}
	pill.Children(func() {
		t := oneLine(c, workspaceName(w), fsSmall, wMedium).TextColor(fg).FontFeatures("tnum").MaxWidth(96)
		if cur {
			t.FontWeight(wSemibold)
		}
		if w.Minimized > 0 {
			ui.Text(c, "−"+strconv.Itoa(w.Minimized)).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine()
		}
		dot := ui.Box(c.Key("ws-dot-"+strconv.Itoa(w.N))).Size(6, 6).Radius(3).Shrink(0).Background(workspaceDot(pal, w))
		if say := workspaceDotWord(w); say != "" {
			dot.Label(say)
		}
	})
}

func workspaceDotWord(w proto.Workspace) string {
	switch {
	case w.Status == proto.Waiting:
		return locales.StatusNeedsYou()
	case w.Status == proto.Failed:
		return locales.StatusFailed()
	case w.Unread:
		return locales.StatusDone()
	case w.Status == proto.Working:
		return locales.StatusWorking()
	}
	return ""
}

func workspaceDot(pal *palette, w proto.Workspace) ui.Color {
	switch {
	case w.Status == proto.Waiting:
		return pal.attention
	case w.Status == proto.Failed:
		return pal.danger
	case w.Unread:
		return pal.done
	case w.Status == proto.Working:
		return pal.textFaint
	}
	return ui.Transparent
}

const (
	stripLead     = 6
	stripCountGap = 6
	stripRule     = 14
)

func (a *App) wsStripW(c *ui.Context, s *proto.Session, card float32) (w float32, compact bool) {
	if s == nil || len(s.Workspaces) == 0 {
		return 0, false
	}
	pills := float32(stripLead)
	for i, ws := range s.Workspaces {
		weight := wMedium
		if ws.N == s.Workspace {
			weight = wSemibold
		}
		pills += max(26, 2*8+min(natural(c, workspaceName(ws), fsSmall, weight), 96)+5+6)
		if i > 0 {
			pills += 2
		}
	}
	full := pills
	if freeWorkspace(s) > 0 {
		full += 2 + 22
	}
	full += stripCountGap + natural(c, locales.SidebarPanes(stripPanes(s)), fsSmall, 0)
	full += stripRule + 1
	pills += stripRule + 1
	switch {
	case card <= 0 || card >= a.chrome.headerPad+full+titleKeep+120:
		return full, false
	case card >= a.chrome.headerPad+pills+120:
		return pills, true
	}
	return 0, false
}

func stripPanes(s *proto.Session) int {
	for _, w := range s.Workspaces {
		if w.N == s.Workspace && w.Panes > 0 {
			return w.Panes
		}
	}
	return len(s.Panes)
}

func (a *App) workspaceStrip(c *ui.Context, pal *palette, s *proto.Session, compact bool) {
	ui.Row(c.Key("ws-strip")).AlignItems(ui.Center).Gap(2).Margin(0, 0, 0, stripLead-2).Shrink(0).Children(func() {
		for _, w := range s.Workspaces {
			a.workspacePill(c, pal, s, w)
		}
		if !compact && freeWorkspace(s) > 0 {
			a.newWorkspaceButton(c, pal, s)
		}
		if !compact {
			ui.Text(c, locales.SidebarPanes(stripPanes(s))).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").
				SingleLine().Shrink(0).Margin(0, 0, 0, stripCountGap-2)
		}
		ui.Box(c).Size(1, 14).Shrink(0).Margin(0, 0, 0, stripRule-2).Background(pal.kbdBorder)
	})
}
