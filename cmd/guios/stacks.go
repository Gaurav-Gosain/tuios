package main

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const stackRowH = 26

func stackMembers(s *proto.Session, p *proto.Pane) []*proto.Pane {
	if s == nil || p == nil || p.Stack == "" {
		return nil
	}
	list := []*proto.Pane{p}
	for i := range s.Stacked {
		if s.Stacked[i].Stack == p.Stack {
			list = append(list, &s.Stacked[i])
		}
	}
	if len(list) < 2 {
		return nil
	}
	slices.SortStableFunc(list, func(x, y *proto.Pane) int { return x.StackIndex - y.StackIndex })
	return list
}

func (a *App) stackRows(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, above bool) {
	members := stackMembers(s, p)
	at := slices.Index(members, p)
	if at < 0 {
		return
	}
	rows, key := members[at+1:], "stack-below"
	if above {
		rows, key = members[:at], "stack-above"
	}
	if len(rows) == 0 {
		return
	}
	sid := s.ID
	ui.Column(c.Key(key)).Shrink(0).Children(func() {
		for _, m := range rows {
			id, name := m.ID, m.PaneName()
			row := ui.Row(c.Key("stack-row-"+id)).Height(stackRowH).Shrink(0).Padding(0, 6, 0, 12).Gap(8).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Label(locales.StackOpenRow(name)).Background(pal.cardDim)
			hovered := row.Hovered()
			if hovered {
				row.Background(pal.rowHover)
			}
			if row.Clicked() {
				a.defer_(func() { a.stackOpen(sid, id) })
			}
			rowTooltip(c, row, "stack-tip-"+id, locales.StackOpenRow(name))
			row.Children(func() {
				ui.Icon(c, chevronIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
				a.paneIcon(c, pal, m, 12)
				oneLine(c, name, fsSmall, wMedium).TextColor(pal.textMuted)
				ui.Spacer(c)
				if hovered {
					iconButton(c, "stack-out-"+id, splitDownIcon, locales.StackTakeOut(name), pal, func() {
						a.defer_(func() { a.unstackPane(sid, id) })
					})
				}
			})
		}
	})
}

func (a *App) stackOpen(sid, pane string) {
	if s := a.session(sid); s != nil {
		a.arrange(s, "stack.open", func(p *proto.ArrangeParams) { p.Pane = pane })
	}
}

func (a *App) unstackPane(sid, pane string) {
	if s := a.session(sid); s != nil {
		a.arrange(s, "unstack", func(p *proto.ArrangeParams) { p.Pane = pane })
	}
}

func (a *App) stackJoin(sid, pane, target string) {
	if s := a.session(sid); s != nil {
		a.arrange(s, "stack", func(p *proto.ArrangeParams) { p.Pane, p.Target = pane, target })
	}
}

func (a *App) focusedPane(s *proto.Session) *proto.Pane {
	id := a.focusOf(s)
	for i := range s.Panes {
		if s.Panes[i].ID == id {
			return &s.Panes[i]
		}
	}
	return nil
}

func stackFloats(s *proto.Session, id string) bool {
	return s.Arrange != nil && slices.Contains(s.Arrange.Float, id)
}

func (a *App) stackWith() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	if s.LayoutMode != "bsp" {
		a.toast(locales.StackSplitOnly())
		return
	}
	from := a.focusedPane(s)
	if from == nil || stackFloats(s, from.ID) {
		a.toast(locales.StackNoOther())
		return
	}
	sid, pane := s.ID, from.ID
	var items []paletteItem
	for i := range s.Panes {
		p := &s.Panes[i]
		if p.ID == pane || stackFloats(s, p.ID) || p.Stack != "" && p.Stack == from.Stack {
			continue
		}
		target := p.ID
		items = append(items, paletteItem{session: s, pane: p, title: p.PaneName(), detail: a.railName(s),
			words: p.PaneName() + " " + p.Process + " " + p.Agent + " stack",
			run:   func() { a.stackJoin(sid, pane, target) }})
	}
	if len(items) == 0 {
		a.toast(locales.StackNoOther())
		return
	}
	a.openPalette()
	a.pal.custom, a.pal.customLabel = items, locales.StackWithLabel()
}

func (a *App) stackStep(d int) {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	p := a.focusedPane(s)
	members := stackMembers(s, p)
	if members == nil {
		a.toast(locales.StackNotIn())
		return
	}
	at := slices.Index(members, p)
	a.stackOpen(s.ID, members[(at+d+len(members))%len(members)].ID)
}

func (a *App) unstackFocused() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	p := a.focusedPane(s)
	if p == nil || p.Stack == "" {
		a.toast(locales.StackNotIn())
		return
	}
	a.unstackPane(s.ID, p.ID)
}

func (a *App) stackedItems() []paletteItem {
	var items []paletteItem
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			sid, name := s.ID, a.railName(s)
			for i := range s.Stacked {
				p := &s.Stacked[i]
				pane := p.ID
				items = append(items, paletteItem{session: s, pane: p, title: p.PaneName(), detail: locales.StackPaletteDetail(name),
					words: name + " " + p.PaneName() + " " + p.Process + " stack pane",
					run:   func() { a.stackOpen(sid, pane) }})
			}
		}
	}
	return items
}
