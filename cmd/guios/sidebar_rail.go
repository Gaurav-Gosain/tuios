package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const sbPanesMax = 4

const sbPaneH = 30

const sbPaneInset = 22

const sbPaneDot = 6

const sbNeedsMax = 3

func (a *App) railSearch(c *ui.Context, pal *palette) {
	row := ui.Row(c.Key("rail-search")).Height(32).Margin(0, 0, 6, 0).Padding(0, 12, 0, 12).Gap(9).AlignItems(ui.Center).
		Radius(rControl).Background(wellColor(pal)).Cursor(ui.CursorPointer).Label(locales.CommonSearch())
	if row.Hovered() {
		row.Background(pal.rowHover)
	}
	if row.Clicked() {
		c.Invalidate()
		a.openPalette()
	}
	row.Children(func() {
		ui.Icon(c, lucideSearch).Size(15, 15).TextColor(pal.textFaint).Shrink(0)
		oneLine(c, locales.CommonSearch(), fsBody, 0).TextColor(pal.textFaint)
		ui.Spacer(c)
		if k := a.keys("palette.open"); k != "" {
			ui.Text(c, k).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Shrink(0)
		}
	})
}

func railHeader(c *ui.Context, pal *palette, key, name string, count int) {
	ui.Row(c.Key(key)).Padding(18, 6, 6, rowInset).Gap(6).AlignItems(ui.Center).Children(func() {
		oneLine(c, name, fsBody, wMedium).TextColor(pal.textMuted)
		if count > 0 {
			ui.Text(c, strconv.Itoa(count)).FontSize(fsBody).FontWeight(wMedium).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
		}
	})
}

func (a *App) needsSection(c *ui.Context, pal *palette) {
	if !a.ck.loaded || len(a.sbNeeds) == 0 {
		return
	}
	shown := 0
	for k := range a.sbNeeds {
		if a.sbNeeds[k].Agent >= 0 {
			shown++
		}
	}
	if shown == 0 {
		return
	}
	ui.Column(c.Key("needs")).Children(func() {
		railHeader(c, pal, "needs-hdr", locales.StatusNeedsYou(), shown)
		n := 0
		for k := range a.sbNeeds {
			nd := &a.sbNeeds[k]
			if nd.Agent < 0 || nd.Agent >= len(a.ck.agents) {
				continue
			}
			if n == sbNeedsMax {
				a.moreRow(c, pal, "needs-more", locales.SidebarMoreAgents(shown-sbNeedsMax), func() { a.showInCockpit("") })
				break
			}
			n++
			a.agentRow(c, pal, a.ck.agents[nd.Agent], nd)
			a.subagentRows(c, pal, a.ck.agents[nd.Agent])
		}
	})
}

func (a *App) moreRow(c *ui.Context, pal *palette, key, label string, fn func()) {
	more := ui.Row(c.Key(key)).Height(sbMoreH).Padding(0, 10, 0, rowInset+24).AlignItems(ui.Center).Radius(rRow).Cursor(ui.CursorPointer)
	if more.Hovered() {
		more.Background(pal.rowHover)
	}
	if more.Clicked() {
		c.Invalidate()
		fn()
	}
	more.Children(func() {
		ui.Text(c, label).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine()
	})
}

func (a *App) shellPanes(s *proto.Session) ([]*proto.Pane, []string) {
	if len(s.Panes)+len(s.Others) < 2 {
		return nil, nil
	}
	agents := map[string]bool{}
	for _, r := range a.sessionAgents(s, a.sbNeeds) {
		agents[a.ck.agents[r.i].Window] = true
	}
	var panes []*proto.Pane
	var nums []int
	at := map[string]int{}
	for k, id := range paneOrder(s) {
		at[id] = k
	}
	idx := make([]int, 0, len(s.Panes))
	for i := range s.Panes {
		idx = append(idx, i)
	}
	slices.SortStableFunc(idx, func(x, y int) int {
		px, okx := at[s.Panes[x].ID]
		py, oky := at[s.Panes[y].ID]
		switch {
		case okx && oky:
			return px - py
		case okx:
			return -1
		case oky:
			return 1
		}
		return x - y
	})
	for _, i := range idx {
		if p := &s.Panes[i]; !agents[p.ID] && p.Agent == "" {
			panes = append(panes, p)
			nums = append(nums, i+1)
		}
	}
	if len(panes) == 0 {
		return nil, nil
	}
	h := a.hostOf(s.ID)
	details := make([]string, len(panes))
	names := map[string]int{}
	for _, p := range panes {
		names[p.PaneName()]++
	}
	seen := map[string]int{}
	for k, p := range panes {
		if names[p.PaneName()] > 1 {
			details[k] = paneFolder(s, p, h)
		}
		seen[p.PaneName()+"\x00"+details[k]]++
	}
	for k, p := range panes {
		if seen[p.PaneName()+"\x00"+details[k]] > 1 {
			if details[k] != "" {
				details[k] += " · "
			}
			details[k] += locales.SidebarPaneNumber(strconv.Itoa(nums[k]))
		}
	}
	return panes, details
}

func (a *App) railRows(c *ui.Context, pal *palette, s *proto.Session) {
	if !a.treeShown(s) {
		return
	}
	defer a.minimizedRows(c, pal, s)
	agents := a.sessionAgents(s, a.sbNeeds)
	panes, details := a.shellPanes(s)
	if len(agents)+len(panes) == 0 {
		return
	}
	pos := paneRank(s)
	focus := s.Focus
	if f := a.focus[s.ID]; f != "" {
		focus = f
	}
	h := a.hostOf(s.ID)
	ui.Column(c.Key("rail-"+s.ID)).Margin(0, 0, 4, 0).Children(func() {
		i, j := 0, 0
		for n := 0; i < len(agents) || j < len(panes); n++ {
			if n == sbRailMax {
				sid := s.ID
				a.moreRow(c, pal, "rail-more", locales.SidebarMorePanes(len(agents)-i+len(panes)-j), func() { a.selectSession(sid) })
				return
			}
			if j >= len(panes) || i < len(agents) && pos[a.ck.agents[agents[i].i].Window] < pos[panes[j].ID] {
				ag := a.ck.agents[agents[i].i]
				a.agentPaneRow(c, pal, s, ag, agents[i].need, ag.Window == focus)
				a.subagentRows(c, pal, ag)
				i++
				continue
			}
			p := panes[j]
			a.paneRow(c, pal, s, p, details[j], p.ID == focus && s.ID == a.selected, h)
			j++
		}
	})
}

const sbRailMax = sbPanesMax + sbAgentsMax

func paneRank(s *proto.Session) map[string]int {
	at := map[string]int{}
	for k, id := range paneOrder(s) {
		at[id] = k
	}
	n := len(at)
	for _, p := range s.Panes {
		if _, ok := at[p.ID]; !ok {
			at[p.ID] = n
			n++
		}
	}
	for _, p := range s.Others {
		if _, ok := at[p.ID]; !ok {
			at[p.ID] = n
			n++
		}
	}
	return at
}

func paneFolder(s *proto.Session, p *proto.Pane, h *host) string {
	d, root := p.WorkDir(), s.WorkDir()
	if d == "" || d == root {
		return ""
	}
	if h != nil && h.shortDir(d) == "~" {
		return "~"
	}
	if r, err := filepath.Rel(root, d); err == nil && root != "" && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return proto.DirName(d)
}

func (a *App) paneRow(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, detail string, focused bool, h *host) {
	row := ui.Row(c.Key("pn-"+p.ID)).Height(sbPaneH).Padding(0, 10, 0, sbPaneInset).Gap(9).AlignItems(ui.Center).Radius(rControl).
		Cursor(ui.CursorPointer).Label(p.PaneName()).KeepFocus()
	switch {
	case focused:
		row.Background(pal.rowSelected)
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	sid, pid := s.ID, p.ID
	row.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			a.enterPane(sid, pid)
			if a.win != nil {
				a.win.Invalidate()
			}
		}
		return false
	})
	if row.Clicked() {
		c.Invalidate()
		a.enterPane(sid, pid)
	}
	rowTooltip(c, row, "pn-tip-"+p.ID, h.shortDir(p.WorkDir()))
	row.Children(func() {
		ui.Row(c).Width(14).Shrink(0).Justify(ui.Center).Children(func() {
			if p.Status == proto.Idle && !p.Unread || dotted(p.Status) {
				icon := lucideTerminal
				if p.Browser() {
					icon = globeIcon
				}
				ui.Icon(c, icon).Size(14, 14).TextColor(pal.textFaint)
			} else {
				statusIconP(c, pal, p.Status, p.Unread, p.Progress, 12)
			}
		})
		name := oneLine(c, p.PaneName(), fsBody, wRegular).TextColor(pal.textMuted)
		if focused {
			name.TextColor(pal.text)
		}
		smallDot(c, pal, p.Status, sbPaneDot)
		ui.Spacer(c)
		if detail != "" {
			ui.Text(c, detail).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Shrink(2).MaxWidth(110)
		}
	})
}

func (a *App) newSessionRow(c *ui.Context, pal *palette) {
	if len(a.st.Sessions) > 0 {
		return
	}
	row := ui.Row(c.Key("rail-new-session")).Height(hControl).Margin(6, 0, 0, 0).Padding(0, 10, 0, rowInset).Gap(8).AlignItems(ui.Center).
		Radius(rRow).Cursor(ui.CursorPointer).Label(locales.ActionNewSession())
	hovered := row.Hovered()
	if hovered {
		row.Background(pal.rowHover)
	}
	pointerTooltip(c, row, "rail-new-tip", a.tip(locales.ActionNewSession(), "session.new"))
	if row.Clicked() {
		c.Invalidate()
		a.newSession("")
	}
	row.Children(func() {
		fg := pal.textMuted
		if hovered {
			fg = pal.text
		}
		ui.Icon(c, plusIcon).Size(14, 14).TextColor(fg).Shrink(0)
		oneLine(c, locales.ActionNewSession(), fsBody, 0).TextColor(fg)
	})
}

func (a *App) filesRow(c *ui.Context, pal *palette) {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	on := a.rightShown() && a.prefs.Side == sideFiles
	row := ui.Row(c.Key("rail-files")).Height(36).Padding(0, 10, 0, rowInset).Gap(9).AlignItems(ui.Center).
		Radius(rControl).Cursor(ui.CursorPointer).Label(locales.SideFiles())
	switch {
	case on:
		row.Background(pal.rowSelected)
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	pointerTooltip(c, row, "rail-files-tip", a.tip(locales.SidebarFilesTip(), "files.toggle"))
	if row.Clicked() {
		c.Invalidate()
		a.toggleSide(sideFiles)
	}
	row.Children(func() {
		ui.Icon(c, lucideFolder).Size(15, 15).TextColor(pal.textFaint).Shrink(0)
		oneLine(c, locales.SideFiles(), fsBody, wRegular).TextColor(pal.textMuted).Shrink(0)
		ui.Text(c, a.hostOf(s.ID).shortDir(s.WorkDir())).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
	})
}

func worktreeOrder(in []*proto.Session, letter func(*proto.Session) string) (out []*proto.Session, nested map[string]bool) {
	mains := map[string]bool{}
	for _, s := range in {
		if s.Checkout != nil && !s.Checkout.Linked {
			mains[s.Checkout.RepoRoot] = true
		}
	}
	under := map[string][]*proto.Session{}
	for _, s := range in {
		if k := s.Checkout; k != nil && k.Linked && mains[k.RepoRoot] {
			under[k.RepoRoot] = append(under[k.RepoRoot], s)
		}
	}
	if len(under) == 0 {
		return in, nil
	}
	for _, ss := range under {
		slices.SortStableFunc(ss, func(x, y *proto.Session) int {
			lx, ly := letter(x), letter(y)
			if lx == "" || ly == "" {
				return 0
			}
			return strings.Compare(lx, ly)
		})
	}
	nested = map[string]bool{}
	out = make([]*proto.Session, 0, len(in))
	first := map[string]int{}
	for i, s := range in {
		if k := s.Checkout; k != nil && !k.Linked {
			if _, ok := first[k.RepoRoot]; !ok {
				first[k.RepoRoot] = i
			}
		}
	}
	for i, s := range in {
		if k := s.Checkout; k != nil && k.Linked && mains[k.RepoRoot] {
			continue
		}
		out = append(out, s)
		if k := s.Checkout; k != nil && !k.Linked && first[k.RepoRoot] == i {
			for _, w := range under[k.RepoRoot] {
				out = append(out, w)
				nested[w.ID] = true
			}
		}
	}
	return out, nested
}

func (a *App) enterPane(sid, pane string) {
	if a.selected != sid {
		a.selectSession(sid)
	}
	if t := a.session(sid); t != nil {
		a.setFocus(t, pane)
		a.focusTerminal()
	}
}

func (a *App) minimizedRows(c *ui.Context, pal *palette, s *proto.Session) {
	if len(s.Minimized) == 0 {
		return
	}
	key := "minimized:" + s.ID
	open := a.prefs.Collapsed[key]
	hdr := ui.Row(c.Key("min-"+s.ID)).Height(sbMoreH).Padding(0, 10, 0, rowInset+4).Gap(6).AlignItems(ui.Center).Radius(rRow).
		Cursor(ui.CursorPointer).Label(locales.SidebarMinimized(strconv.Itoa(len(s.Minimized))))
	if hdr.Hovered() {
		hdr.Background(pal.rowHover)
	}
	if hdr.Clicked() {
		c.Invalidate()
		if a.prefs.Collapsed == nil {
			a.prefs.Collapsed = map[string]bool{}
		}
		if open {
			delete(a.prefs.Collapsed, key)
		} else {
			a.prefs.Collapsed[key] = true
		}
		a.savePrefs()
	}
	rowTooltip(c, hdr, "min-tip-"+s.ID, locales.SidebarMinimizedTip())
	hdr.Children(func() {
		chev := ui.Icon(c, chevronIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
		chev.Rotate(chev.AnimateTo("turn", 90*b2f(open), ui.Snappy))
		ui.Text(c, locales.SidebarMinimized(strconv.Itoa(len(s.Minimized)))).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine()
	})
	if !open {
		return
	}
	h := a.hostOf(s.ID)
	for i := range s.Minimized {
		p := &s.Minimized[i]
		sid, pid := s.ID, p.ID
		row := ui.Row(c.Key("minpn-"+p.ID)).Height(sbPaneH).Padding(0, 10, 0, rowInset+24).Gap(8).AlignItems(ui.Center).Radius(rRow).
			Cursor(ui.CursorPointer).Label(locales.SidebarRestorePane(p.PaneName()))
		if row.Hovered() {
			row.Background(pal.rowHover)
		}
		if row.Clicked() {
			c.Invalidate()
			a.restorePane(sid, pid)
		}
		rowTooltip(c, row, "minpn-tip-"+p.ID, locales.SidebarRestorePane(p.PaneName()))
		row.Children(func() {
			ui.Textf(c, "%d", i+1).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
			oneLine(c, p.PaneName(), fsSmall, wMedium).TextColor(pal.textMuted)
			ui.Spacer(c)
			if d := paneFolder(s, p, h); d != "" {
				ui.Text(c, d).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Shrink(2).MaxWidth(110)
			}
		})
	}
}

func (a *App) restorePane(sid, pid string) {
	s := a.session(sid)
	if s == nil {
		return
	}
	a.arrange(s, "restore", func(p *proto.ArrangeParams) { p.Pane = pid })
}
