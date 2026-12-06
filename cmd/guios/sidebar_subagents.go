package main

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	sbSubH        = 22
	sbSubNoteH    = 18
	sbSubRowsMax  = 6
	sbSubIndent   = rowInset + 24
	sbSubMarkSize = 7
)

func (a *App) subagentView() config.SidebarSubagentView {
	if a.tk.reg == nil || a.tk.reg.GetConfig() == nil {
		return config.DefaultSidebarSubagentView()
	}
	return config.ResolveSidebarSubagentView(a.tk.reg.GetConfig().Appearance.Sidebar, nil)
}

func subagentKey(ag client.Agent) string { return ag.Key() }

func (a *App) subagentsOpen(ag client.Agent, v config.SidebarSubagentView) bool {
	if open, ok := a.subOpen[subagentKey(ag)]; ok {
		return open
	}
	return !v.Collapsible() || v.Collapse == config.SidebarSubagentCollapseExpanded
}

func (a *App) toggleSubagents(ag client.Agent) {
	if a.subOpen == nil {
		a.subOpen = map[string]bool{}
	}
	a.subOpen[subagentKey(ag)] = !a.subagentsOpen(ag, a.subagentView())
}

func (a *App) toggleFocusedSubagents() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := a.focusOf(s)
	for _, ag := range a.ck.agents {
		if ag.Host == "" && ag.Window == id {
			if len(ag.SubagentList) == 0 {
				a.toast(locales.SubagentsNone())
				return
			}
			a.toggleSubagents(ag)
			return
		}
	}
	a.toast(locales.SubagentsNoAgent())
}

func subagentsShown(list []daemonclient.SubagentInfo, v config.SidebarSubagentView, now time.Time) []daemonclient.SubagentInfo {
	out := make([]daemonclient.SubagentInfo, 0, len(list))
	for _, s := range list {
		if v.Hide && s.State != "running" && s.EndedAt > 0 && now.Sub(time.Unix(0, s.EndedAt)) > v.HideAfter {
			continue
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(x, y daemonclient.SubagentInfo) int {
		return b2i(y.State == "running") - b2i(x.State == "running")
	})
	return out
}

func (a *App) subagentRows(c *ui.Context, pal *palette, ag client.Agent) {
	if len(ag.SubagentList) == 0 {
		return
	}
	v := a.subagentView()
	open := a.subagentsOpen(ag, v)
	if !open && !v.Collapsible() {
		return
	}
	now := c.Now()
	list := subagentsShown(ag.SubagentList, v, now)
	if len(list) == 0 {
		return
	}
	running := 0
	for _, s := range list {
		if s.State == "running" {
			running++
		}
	}
	if running > 0 {
		c.After(time.Second)
	}
	heading := locales.SubagentsAll(len(list))
	if running > 0 {
		heading = locales.SubagentsRunning(running)
	}
	ui.Column(c.Key("subs-" + ag.Window)).Children(func() {
		if v.Collapsible() || !v.Rows {
			head := ui.Row(c.Key("head")).Height(sbSubH).Padding(0, 10, 0, sbSubIndent).Gap(6).AlignItems(ui.Center).Radius(rRow).
				Label(heading)
			if v.Collapsible() {
				head.Cursor(ui.CursorPointer)
				if head.Hovered() {
					head.Background(pal.rowHover)
				}
				if head.Clicked() {
					a.defer_(func() { a.toggleSubagents(ag) })
				}
			}
			head.Children(func() {
				if v.Collapsible() {
					icon := chevronIcon
					if open {
						icon = chevronDownIcon
					}
					ui.Icon(c, icon).Size(10, 10).TextColor(pal.textFaint).Shrink(0)
				}
				oneLine(c, heading, fsSmall, 0).TextColor(pal.textMuted)
			})
			if !v.Rows || !open {
				return
			}
		}
		limit := v.MaxRows
		if limit <= 0 {
			limit = sbSubRowsMax
		}
		for i, s := range list {
			if i == limit-1 && len(list) > limit {
				oneLine(c, locales.SubagentsMore(len(list)-i), fsSmall, 0).TextColor(pal.textFaint).Padding(0, 10, 0, sbSubIndent+14).Height(sbSubH)
				break
			}
			a.subagentRow(c, pal, s, v, i == len(list)-1, now)
		}
	})
}

func (a *App) subagentRow(c *ui.Context, pal *palette, s daemonclient.SubagentInfo, v config.SidebarSubagentView, last bool, now time.Time) {
	name := s.Description
	if name == "" || !v.Fields.Name {
		name = s.Type
	}
	note := s.Now
	if s.State != "running" {
		note = s.Result
	}
	ui.Column(c.Key("sub-"+s.ID)).Padding(0, 10, 0, sbSubIndent).Children(func() {
		ui.Row(c).Height(sbSubH).Gap(6).AlignItems(ui.Center).Label(name).Children(func() {
			if v.Tree {
				mark := "├"
				if last {
					mark = "└"
				}
				ui.Text(c, mark).FontSize(fsSmall).TextColor(pal.textFaint).Shrink(0)
			}
			if v.Fields.Mark {
				ui.Box(c).Size(sbSubMarkSize, sbSubMarkSize).Radius(sbSubMarkSize).Shrink(0).Background(subagentColor(pal, s.State))
			}
			oneLine(c, name, fsSmall, 0).TextColor(pal.text).Shrink(1).MinWidth(0)
			if v.Fields.Type && s.Type != "" && name != s.Type {
				chip(c, pal, pal.chip, pal.textMuted, func() { oneLine(c, s.Type, fsCaption, 0) }).Shrink(0)
			}
			ui.Spacer(c)
			if v.Fields.Time && s.StartedAt > 0 {
				end := now
				if s.EndedAt > 0 {
					end = time.Unix(0, s.EndedAt)
				}
				ui.Text(c, shortDuration(end.Sub(time.Unix(0, s.StartedAt)))).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
			}
		})
		if v.Fields.Note && note != "" {
			oneLine(c, note, fsCaption, 0).TextColor(pal.textFaint).Height(sbSubNoteH).Padding(0, 0, 0, 13)
		}
	})
}

func subagentColor(pal *palette, state string) ui.Color {
	switch state {
	case "running":
		return pal.accent
	case "failed":
		return pal.danger
	}
	return pal.textFaint
}

func shortDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m"
	}
	return itoa(int(d.Hours())) + "h"
}
