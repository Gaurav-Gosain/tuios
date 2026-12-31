package sidebar

import (
	"reflect"
	"slices"
	"strconv"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// SubagentRow is the height of a subagent row, in DIPs.
const SubagentRow = 22

const subRowsMax = 6

var (
	subHead  = s.Of(s.Direction(s.Horizontal), s.Height(SubagentRow), s.Padding(0, 10, 0, 62), s.Gap(6), s.Align(s.Center), s.Radius(8))
	subRow   = s.Of(s.Direction(s.Horizontal), s.Height(SubagentRow), s.Padding(0, 10, 0, 62), s.Gap(6), s.Align(s.Center))
	subMark  = s.Of(s.FontSize(12), s.NoShrink(true))
	subDot   = s.Of(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true))
	subName  = s.Of(s.FontSize(12), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
	subChip  = s.Of(s.FontSize(11), s.Padding(1, 5), s.Radius(4), s.SingleLine(true), s.NoShrink(true))
	subTime  = s.Of(s.FontSize(12), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
	subNote  = s.Of(s.FontSize(11), s.Height(18), s.Padding(0, 10, 0, 75), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
	subMore  = s.Of(s.FontSize(12), s.Height(SubagentRow), s.Padding(0, 10, 0, 75), s.SingleLine(true))
	subChev  = s.Of(s.Width(10), s.Height(10), s.NoShrink(true))
	subLabel = s.Of(s.FontSize(12), s.SingleLine(true))
)

func (sb *Sidebar) subView() config.SidebarSubagentView {
	if sb.o.SubagentView != nil {
		return sb.o.SubagentView()
	}
	return config.DefaultSidebarSubagentView()
}

func (sb *Sidebar) subagents(pane string) []daemonclient.SubagentInfo {
	if sb.o.AgentList == nil {
		return nil
	}
	for _, ag := range sb.o.AgentList.Get() {
		if ag.Host == "" && ag.Window == pane {
			return ag.SubagentList
		}
	}
	return nil
}

func (sb *Sidebar) subOpenFor(pane string, v config.SidebarSubagentView) *ui.Signal[bool] {
	o := sb.subOpen[pane]
	if o == nil {
		o = ui.NewSignal(!v.Collapsible() || v.Collapse == config.SidebarSubagentCollapseExpanded)
		sb.subOpen[pane] = o
	}
	return o
}

// ToggleSubagents folds or opens the subagent rows of the focused pane's
// agent, as the toggle_subagents action does.
func (sb *Sidebar) ToggleSubagents() {
	sess := sb.st.Session(sb.st.Selected.Peek())
	if sess == nil {
		return
	}
	pane := sess.Focus.Peek()
	if sb.o.AgentList != nil {
		for _, ag := range sb.o.AgentList.Peek() {
			if ag.Host != "" || ag.Window != pane {
				continue
			}
			if len(ag.SubagentList) == 0 {
				sb.notify(locales.SubagentsNone())
				return
			}
			o := sb.subOpenFor(pane, sb.subView())
			o.Set(!o.Peek())
			return
		}
	}
	sb.notify(locales.SubagentsNoAgent())
}

func (sb *Sidebar) notify(text string) {
	if sb.o.Notify != nil {
		sb.o.Notify(text)
	}
}

func shownSubagents(list []daemonclient.SubagentInfo, v config.SidebarSubagentView, now time.Time) []daemonclient.SubagentInfo {
	out := make([]daemonclient.SubagentInfo, 0, len(list))
	for _, x := range list {
		if v.Hide && x.State != "running" && x.EndedAt > 0 && now.Sub(time.Unix(0, x.EndedAt)) > v.HideAfter {
			continue
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b daemonclient.SubagentInfo) int {
		return boolInt(b.State == "running") - boolInt(a.State == "running")
	})
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (sb *Sidebar) subagentRows(pane string) {
	v := sb.subView()
	open := sb.subOpenFor(pane, v)
	c := ui.Current()
	now := ui.NewSignal(c.Now())
	all := ui.NewMemoFunc(func() []daemonclient.SubagentInfo { return sb.subagents(pane) }, func(a, b []daemonclient.SubagentInfo) bool { return reflect.DeepEqual(a, b) })
	list := ui.NewMemoFunc(func() []daemonclient.SubagentInfo { return shownSubagents(all.Get(), v, now.Get()) }, func(a, b []daemonclient.SubagentInfo) bool { return reflect.DeepEqual(a, b) })
	running := ui.NewMemo(func() int {
		n := 0
		for _, x := range all.Get() {
			if x.State == "running" {
				n++
			}
		}
		return n
	})
	ui.Effect(func() {
		now.Get()
		if running.Get() == 0 || !open.Get() {
			return
		}
		ui.OnCleanup(c.After(time.Second, func() { now.Set(c.Now()) }))
	})
	ui.Show(func() bool { return len(list.Get()) > 0 && (open.Get() || v.Collapsible()) }, func() {
		heading := func() string {
			if n := running.Get(); n > 0 {
				return locales.SubagentsRunning(n)
			}
			return locales.SubagentsAll(len(list.Get()))
		}
		if v.Collapsible() || !v.Rows {
			attrs := []s.Attr{subHead}
			if v.Collapsible() {
				attrs = append(attrs, hover, s.Cursor(s.CursorPointer))
			}
			head := ui.Row().Style(attrs...).Label(heading)
			if v.Collapsible() {
				head.Focusable().Role(ui.RoleButton).Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) })
			}
			head.Children(func() {
				if v.Collapsible() {
					ui.Icon(chevronRight).Style(subChev, s.TextColor(theme.Text4), s.Dynamic(func() s.Attr {
						if open.Get() {
							return s.Rotate(90)
						}
						return s.Attr{}
					}))
				}
				ui.Text(heading).Style(subLabel, s.TextColor(theme.Text3))
			})
		}
		if !v.Rows {
			return
		}
		limit := v.MaxRows
		if limit <= 0 {
			limit = subRowsMax
		}
		rows := ui.NewMemoFunc(func() []daemonclient.SubagentInfo {
			l := list.Get()
			if len(l) > limit {
				return l[:limit-1]
			}
			return l
		}, func(a, b []daemonclient.SubagentInfo) bool { return reflect.DeepEqual(a, b) })
		ui.Show(open.Get, func() {
			ui.For(rows, func(x daemonclient.SubagentInfo) string { return x.ID }, func(x daemonclient.SubagentInfo) {
				last := ui.NewMemo(func() bool {
					r := rows.Get()
					return len(r) > 0 && r[len(r)-1].ID == x.ID && len(list.Get()) <= limit
				})
				subagentRow(x, v, last, now)
			})
			ui.Show(func() bool { return len(list.Get()) > limit }, func() {
				ui.Text(func() string { return locales.SubagentsMore(len(list.Get()) - (limit - 1)) }).Style(subMore, s.TextColor(theme.Text4))
			})
		})
	})
}

func subagentRow(x daemonclient.SubagentInfo, v config.SidebarSubagentView, last ui.Reader[bool], now ui.Reader[time.Time]) {
	name := x.Description
	if name == "" || !v.Fields.Name {
		name = x.Type
	}
	note := x.Now
	if x.State != "running" {
		note = x.Result
	}
	ui.Row().Style(subRow).Label(name).Children(func() {
		if v.Tree {
			ui.Text(func() string {
				if last.Get() {
					return "└"
				}
				return "├"
			}).Style(subMark, s.TextColor(theme.Text4))
		}
		if v.Fields.Mark {
			ui.Box().Style(subDot, s.Background(func() s.Color {
				switch x.State {
				case "running":
					return theme.Work()
				case "failed":
					return theme.Err()
				}
				return theme.Text4()
			}))
		}
		ui.Text(name).Style(subName, s.TextColor(theme.Text2))
		if v.Fields.Type && x.Type != "" && name != x.Type {
			ui.Text(x.Type).Style(subChip, s.Background(theme.Fill), s.TextColor(theme.Text3))
		}
		ui.Box().Style(spacer)
		if v.Fields.Time && x.StartedAt > 0 {
			ui.Text(func() string {
				end := now.Get()
				if x.EndedAt > 0 {
					end = time.Unix(0, x.EndedAt)
				}
				return shortDuration(end.Sub(time.Unix(0, x.StartedAt)))
			}).Style(subTime, s.TextColor(theme.Text4))
		}
	})
	if v.Fields.Note && note != "" {
		ui.Text(note).Style(subNote, s.TextColor(theme.Text3))
	}
}

func shortDuration(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	}
	return strconv.Itoa(int(d.Hours())) + "h"
}
