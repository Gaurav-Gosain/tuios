package agents

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func iconSVG(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	icSparkle   = iconSVG(`<path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8M18.4 5.6 5.6 18.4"/>`)
	icSearch    = iconSVG(`<circle cx="11" cy="11" r="7.5"/><path d="m20.5 20.5-4.2-4.2"/>`)
	icPlus      = iconSVG(`<path d="M5 12h14M12 5v14"/>`)
	icBack      = iconSVG(`<path d="m15 18-6-6 6-6"/>`)
	icChevRight = iconSVG(`<path d="m9 18 6-6-6-6"/>`)
	icPrompt    = iconSVG(`<polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/>`)
	icCheck     = iconSVG(`<circle cx="12" cy="12" r="9"/><path d="m9 12 2 2 4-4"/>`)
	icQuestion  = iconSVG(`<circle cx="12" cy="12" r="9"/><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"/><line x1="12" x2="12.01" y1="17" y2="17"/>`)
	icSpin      = iconSVG(`<path d="M21 12a9 9 0 1 1-6.219-8.56"/>`)
	icFile      = iconSVG(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>`)
	icEdit      = iconSVG(`<path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/>`)
	icReview    = iconSVG(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="m9 15 2 2 4-4"/>`)
	icPaperclip = iconSVG(`<path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/>`)
	icSend      = iconSVG(`<path d="M12 19V5"/><path d="m5 12 7-7 7 7"/>`)
	icClock     = iconSVG(`<circle cx="12" cy="12" r="9"/><polyline points="12 7 12 12 15 14"/>`)
	icArchive   = iconSVG(`<rect width="20" height="5" x="2" y="3" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"/><path d="M10 12h4"/>`)
	icBoard     = iconSVG(`<rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/>`)
	icMail      = iconSVG(`<rect width="20" height="16" x="2" y="4" rx="2"/><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"/>`)
	icServer    = iconSVG(`<rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><line x1="6" x2="6.01" y1="6" y2="6"/><line x1="6" x2="6.01" y1="18" y2="18"/>`)
	icBranch    = iconSVG(`<line x1="6" x2="6" y1="3" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/>`)
	icFilter    = iconSVG(`<line x1="4" x2="14" y1="7" y2="7"/><line x1="18" x2="20" y1="7" y2="7"/><circle cx="16" cy="7" r="2"/><line x1="4" x2="8" y1="17" y2="17"/><line x1="12" x2="20" y1="17" y2="17"/><circle cx="10" cy="17" r="2"/>`)
)

var (
	topBarSt     = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	crumbBtn     = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfacePressed)))
	stageWrap    = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 12, 12), s.Gap(12), s.MinHeight(0))
	listPane     = s.Of(s.Height(s.Fill), s.NoShrink(true), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	detailPane   = s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	listHead     = s.Of(s.Direction(s.Horizontal), s.Padding(16, 16, 12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	listTitle    = s.Of(s.FontSize(17.5), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	newBtn       = s.Of(s.Direction(s.Horizontal), s.Height(32), s.Padding(0, 12), s.Gap(6), s.Radius(8), s.BorderWidth(1), s.Align(s.Center), s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.NoShrink(true), s.Cursor(s.CursorPointer))
	searchRow    = s.Of(s.Direction(s.Horizontal), s.Margin(0, 16, 12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	searchWrap   = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0, 11), s.Gap(8), s.Align(s.Center), s.Radius(9), s.BorderWidth(1))
	filterBtn    = s.Of(s.Width(34), s.Height(34), s.Radius(9), s.BorderWidth(1), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer))
	searchIn     = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13))
	groupHead    = s.Of(s.Direction(s.Horizontal), s.Padding(12, 16, 6, 16), s.Align(s.Center))
	groupTitle   = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.Grow(1))
	groupCount   = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.FontFeatures("tnum"))
	agentCard    = s.Of(s.Direction(s.Horizontal), s.Margin(3, 12), s.Padding(12, 12), s.Gap(11), s.Radius(11), s.BorderWidth(1), s.Align(s.Start), s.Cursor(s.CursorPointer))
	agentTile    = s.Of(s.Width(34), s.Height(34), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	agentInfo    = s.Of(s.Grow(1), s.MinWidth(0), s.Gap(4))
	agentNameRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill))
	agentName    = s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
	agentAge     = s.Of(s.FontSize(12), s.NoShrink(true), s.FontFeatures("tnum"))
	agentMeta    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Width(s.Fill))
	agentPrev    = s.Of(s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.Width(s.Fill))
	listFoot     = s.Of(s.Direction(s.Horizontal), s.Height(42), s.Padding(0, 12), s.Gap(4), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.NoShrink(true))
	footBtn      = s.Of(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 9), s.Gap(6), s.Radius(7), s.Align(s.Center), s.FontSize(12.5), s.Cursor(s.CursorPointer))

	detailHead  = s.Of(s.Direction(s.Horizontal), s.Padding(18, 28, 12, 28), s.Gap(14), s.Align(s.Center), s.NoShrink(true))
	detailTile  = s.Of(s.Width(38), s.Height(38), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	detailTitle = s.Of(s.FontSize(16.5), s.FontWeight(s.Semibold), s.SingleLine(true))
	detailSub   = s.Of(s.FontSize(13), s.SingleLine(true))
	tabsBar     = s.Of(s.Direction(s.Horizontal), s.Height(40), s.Padding(0, 28), s.Gap(22), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.NoShrink(true))
	tabItem     = s.Of(s.Direction(s.Horizontal), s.Height(40), s.Gap(7), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13.5), s.FontWeight(s.Medium), s.BorderWidth(0, 0, 2, 0), s.Cursor(s.CursorPointer))

	threadWrap  = s.Of(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	msgBlock    = s.Of(s.Width(s.Fill), s.Gap(6))
	msgHead     = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	msgAuthor   = s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold))
	msgTime     = s.Of(s.FontSize(12), s.FontFeatures("tnum"))
	msgBody     = s.Of(s.FontSize(14.5), s.LineHeight(1.55))
	workCard    = s.Of(s.Width(s.Fill), s.Radius(11), s.BorderWidth(1), s.Padding(4, 0), s.Overflow(s.Clip))
	workStepRow = s.Of(s.Direction(s.Horizontal), s.Height(38), s.Padding(0, 16), s.Gap(10), s.Align(s.Center))
	workStepCmd = s.Of(s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))

	askCard     = s.Of(s.Width(s.Fill), s.Radius(14), s.BorderWidth(1), s.Padding(20, 24), s.Gap(16))
	askBadge    = s.Of(s.Direction(s.Horizontal), s.Gap(7), s.Align(s.Center))
	askTitle    = s.Of(s.FontSize(17.5), s.FontWeight(s.Semibold), s.LineHeight(1.35))
	askOptRow   = s.Of(s.Direction(s.Horizontal), s.Gap(12), s.Width(s.Fill), s.Wrap(true))
	askOptCard  = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(145), s.Height(44), s.Padding(0, 14), s.Gap(10), s.Align(s.Center), s.Radius(10), s.BorderWidth(1.5), s.Cursor(s.CursorPointer))
	optKeyCap   = s.Of(s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.FontSize(12), s.FontWeight(s.Medium), s.BorderWidth(1), s.NoShrink(true))
	askFoot     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Width(s.Fill))
	sendAnsBtn  = s.Of(s.Direction(s.Horizontal), s.Height(38), s.Padding(0, 18), s.Gap(8), s.Radius(9), s.Align(s.Center), s.FontSize(13.5), s.FontWeight(s.Semibold), s.Cursor(s.CursorPointer), s.NoShrink(true))
	composerBar = s.Of(s.Direction(s.Horizontal), s.Margin(0, 28, 20, 28), s.Height(48), s.Padding(0, 12, 0, 16), s.Gap(12), s.Align(s.Center), s.Radius(12), s.BorderWidth(1), s.NoShrink(true))
	composerIn  = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13.5))
	sendCircle  = s.Of(s.Width(30), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true))
)

// TopBar renders the Iris Agents breadcrumb bar above the Agents view.
func (c *Controller) TopBar(st *store.Store) {
	cur := ui.NewMemo(func() *store.Session { return st.Session(st.Selected.Get()) })
	branch := ui.NewMemo(func() string {
		sess := cur.Get()
		if sess == nil {
			return ""
		}
		d := sess.Data.Get()
		if d.Git != nil && d.Git.Branch != "" {
			return d.Git.Branch
		}
		if d.Checkout != nil && d.Checkout.Branch != "" {
			return d.Checkout.Branch
		}
		return ""
	})
	bar := ui.Current().TitleBar()
	ui.Row().Style(topBarSt, s.PaddingEnd(func() float32 { return bar.Get().Right + 16 })).DragWindow().Children(func() {
		ui.Row().Style(crumbBtn).Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(func() {
			c.Open.Set(false)
			if c.OnBack != nil {
				c.OnBack()
			}
		}).Children(func() {
			ui.Icon(icBack).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3))
			ui.Text(func() string {
				if sess := cur.Get(); sess != nil {
					return sess.Name.Get()
				}
				return "Sessions"
			}).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		})
		ui.Icon(icChevRight).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text4))
		ui.Text(func() string {
			switch c.ViewMode.Get() {
			case "board":
				return "Board"
			case "mail":
				return "Mail"
			case "archive":
				return "Archive"
			default:
				return "Agents"
			}
		}).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return branch.Get() != "" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center), s.Margin(0, 8, 0, 0)).Children(func() {
				ui.Icon(icBranch).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
				ui.Text(branch.Get).Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
			})
		})
		ui.Row().Style(crumbBtn, s.NoShrink(true), s.Background(theme.Fill)).Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(func() {
			c.Open.Set(false)
			if c.OnBack != nil {
				c.OnBack()
			}
		}).Children(func() {
			ui.Icon(icPrompt).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
			ui.Text("Show panes").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		})
	})
}

// View renders the Iris two-column Agents screen (fleet list + conversation).
// On narrow windows in board mode, the redundant left list hides so the three
// board columns keep readable width.
func (c *Controller) View() {
	win := ui.Current().Size()
	showList := ui.NewMemo(func() bool {
		if c.ViewMode.Get() == "board" {
			w := win.Get().Width
			return w <= 0 || w >= 1120
		}
		return true
	})
	ui.Row().Style(stageWrap).Focusable().AutoFocus().OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods == 0 && ev.Key == ui.KeyEscape && c.OnBack != nil {
			c.OnBack()
			return true
		}
		return false
	}).Children(func() {
		ui.Show(showList.Get, func() {
			c.listColumn()
		})
		c.detailColumn()
	})
}

type listHeader struct {
	title string
	count int
}

type listState struct {
	keys    []string
	headers map[string]listHeader
	rows    []Row
	idx     map[string]int
}

func (ls listState) row(key string) Row {
	if i, ok := ls.idx[key]; ok && i >= 0 && i < len(ls.rows) {
		return ls.rows[i]
	}
	return Row{}
}

func buildListState(rows []Row, query, filter, groupBy string) listState {
	q := strings.ToLower(strings.TrimSpace(query))
	var filtered []int
	for i, r := range rows {
		if filter == "needs" && r.Group != appui.GroupNeeds {
			continue
		}
		if filter == "working" && r.Group != appui.GroupWorking {
			continue
		}
		if filter == "done" && r.Group != appui.GroupDone {
			continue
		}
		if q != "" {
			hay := strings.ToLower(r.Name + " " + r.Session + " " + r.Machine + " " + r.Preview + " " + r.Harness)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, i)
	}
	keys := make([]string, 0, len(filtered)+4)
	headers := make(map[string]listHeader, 4)
	idx := make(map[string]int, len(filtered))
	if groupBy == "session" || groupBy == "machine" {
		var order []string
		buckets := map[string][]int{}
		for _, ri := range filtered {
			r := rows[ri]
			title := r.Session
			if groupBy == "machine" {
				title = r.Machine
				if title == "" {
					title = "This machine"
				}
			}
			if title == "" {
				title = "Other"
			}
			if _, ok := buckets[title]; !ok {
				order = append(order, title)
			}
			buckets[title] = append(buckets[title], ri)
		}
		for i, title := range order {
			list := buckets[title]
			hk := "g:" + strconv.Itoa(i)
			keys = append(keys, hk)
			headers[hk] = listHeader{title: title, count: len(list)}
			for _, ri := range list {
				k := rows[ri].Key
				keys = append(keys, k)
				idx[k] = ri
			}
		}
		return listState{keys: keys, headers: headers, rows: rows, idx: idx}
	}
	var byGroup [4][]int
	for _, ri := range filtered {
		g := int(rows[ri].Group)
		if g < 0 || g >= len(byGroup) {
			g = int(appui.GroupQuiet)
		}
		byGroup[g] = append(byGroup[g], ri)
	}
	titles := [4]string{"Needs you", "Working", "Done", "Quiet"}
	for g, list := range byGroup {
		if len(list) == 0 {
			continue
		}
		hk := "g:" + strconv.Itoa(g)
		keys = append(keys, hk)
		headers[hk] = listHeader{title: titles[g], count: len(list)}
		for _, ri := range list {
			k := rows[ri].Key
			keys = append(keys, k)
			idx[k] = ri
		}
	}
	return listState{keys: keys, headers: headers, rows: rows, idx: idx}
}

func (c *Controller) listColumn() {
	state := ui.NewMemoFunc(func() listState {
		return buildListState(c.Rows.Get(), c.Query.Get(), c.Filter.Get(), c.GroupBy.Get())
	}, func(_, _ listState) bool { return false })
	keys := ui.NewMemoFunc(func() []string { return state.Get().keys }, slices.Equal)
	sel := ui.NewSelector[string](c.Selected)
	win := ui.Current().Size()
	ui.Column().Style(listPane, s.Width(func() float32 { return theme.ListPaneWidthFor(win.Get().Width) }), s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(listHead, s.Dynamic(func() s.Attr {
			if win.Get().Width > 0 && win.Get().Width < 860 {
				return s.Padding(12, 10, 10, 12)
			}
			return s.Attr{}
		})).Children(func() {
			ui.Text("Agents").Style(listTitle, s.TextColor(theme.Text), s.Dynamic(func() s.Attr {
				if win.Get().Width > 0 && win.Get().Width < 860 {
					return s.FontSize(15)
				}
				return s.Attr{}
			}))
			ui.Row().Style(newBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text), s.Dynamic(func() s.Attr {
				if win.Get().Width > 0 && win.Get().Width < 860 {
					return s.Of(s.Height(28), s.Padding(0, 8), s.Gap(4), s.FontSize(11.5))
				}
				return s.Attr{}
			})).
				Focusable().Role(ui.RoleButton).Label("New agent").
				OnClick(func() {
					if c.OnNew != nil {
						c.OnNew()
					}
				}).Children(func() {
				ui.Icon(icPlus).Style(s.Width(13), s.Height(13), s.NoShrink(true))
				ui.Text("New agent").Style(s.SingleLine(true))
			})
		})
		ui.Row().Style(searchRow, s.Dynamic(func() s.Attr {
			if win.Get().Width < 820 {
				return s.Of(s.Margin(0, 10, 12, 12), s.Gap(6))
			}
			return s.Attr{}
		})).Children(func() {
			ui.Row().Style(searchWrap, s.Background(theme.Well), s.BorderColor(theme.Line), s.FocusWithin(s.BorderColor(s.Palette.Accent)), s.Dynamic(func() s.Attr {
				if win.Get().Width < 820 {
					return s.Of(s.Padding(0, 8), s.Gap(6))
				}
				return s.Attr{}
			})).Children(func() {
				ui.Icon(icSearch).Style(s.Width(15), s.Height(15), s.TextColor(theme.Text3), s.NoShrink(true))
				in := ui.TextInputBase(c.Query).Placeholder("Find an agent")
				in.Style(searchIn, s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).Label("Find an agent").FocusRing(false)
			})
			ui.Box().Style(filterBtn,
				s.Background(func() s.Color {
					if c.Filter.Get() != "all" {
						return theme.AccentSoft()
					}
					return theme.Well()
				}),
				s.BorderColor(func() s.Color {
					if c.Filter.Get() != "all" {
						return theme.AccentLine()
					}
					return theme.Line()
				}),
			).Focusable().Role(ui.RoleButton).Label("Filter agents").Tooltip("Cycle filter: all, needs you, working").OnClick(func() {
				switch c.Filter.Peek() {
				case "all":
					c.Filter.Set("needs")
				case "needs":
					c.Filter.Set("working")
				default:
					c.Filter.Set("all")
				}
			}).Children(func() {
				ui.Icon(icFilter).Style(s.Width(15), s.Height(15), s.TextColor(func() s.Color {
					if c.Filter.Get() != "all" {
						return theme.AccentText()
					}
					return theme.Text3()
				}))
			})
			ui.Show(c.MultiMachine, func() {
				ui.Box().Style(filterBtn,
					s.Background(func() s.Color {
						if c.GroupBy.Get() == "machine" {
							return theme.AccentSoft()
						}
						return theme.Well()
					}),
					s.BorderColor(func() s.Color {
						if c.GroupBy.Get() == "machine" {
							return theme.AccentLine()
						}
						return theme.Line()
					}),
				).Focusable().Role(ui.RoleButton).Label("Group by machine").Tooltip("Group agents by machine").OnClick(func() {
					if c.GroupBy.Peek() == "machine" {
						c.GroupBy.Set("state")
					} else {
						c.GroupBy.Set("machine")
					}
				}).Children(func() {
					ui.Icon(icServer).Style(s.Width(15), s.Height(15), s.TextColor(func() s.Color {
						if c.GroupBy.Get() == "machine" {
							return theme.AccentText()
						}
						return theme.Text3()
					}))
				})
			})
		})
		ui.Show(func() bool { return c.Filter.Get() != "all" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(0, 14, 8, 14), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(func() string {
					switch c.Filter.Get() {
					case "needs":
						return "Showing: Needs you"
					case "working":
						return "Showing: Working"
					case "done":
						return "Showing: Done"
					}
					return "Filtered"
				}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(func() s.Color {
					if c.Filter.Get() == "needs" && c.NeedsCount.Get() > 0 {
						return theme.Need()
					}
					return theme.AccentText()
				}), s.Grow(1))
				ui.ButtonBase().Style(s.Padding(2, 8), s.Radius(6), s.Background(theme.Fill), s.FontSize(11.5), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer)).
					Label("Show all agents").OnClick(func() { c.Filter.Set("all") }).
					Children(func() { ui.Text("Show all") })
			})
		})
		ui.Show(func() bool { return c.GroupBy.Get() != "state" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(0, 14, 8, 14), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(func() string { return "Grouped by " + c.GroupBy.Get() }).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.AccentText), s.Grow(1))
				ui.ButtonBase().Style(s.Padding(2, 8), s.Radius(6), s.Background(theme.Fill), s.FontSize(11.5), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer)).
					Label("Reset grouping").OnClick(func() { c.GroupBy.Set("state") }).
					Children(func() { ui.Text("Reset") })
			})
		})
		ui.Show(func() bool { return len(c.Marked.Get()) > 0 }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(6, 12), s.Margin(0, 12, 8, 12), s.Gap(8), s.Align(s.Center), s.Radius(8),
				s.Background(theme.AccentSoft), s.BorderWidth(1), s.BorderColor(theme.AccentLine), s.NoShrink(true)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%d marked", len(c.Marked.Get())) }).
					Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.AccentText), s.Grow(1))
				ui.ButtonBase().Style(s.Padding(3, 8), s.Radius(6), s.Background(theme.Fill), s.FontSize(11.5), s.TextColor(theme.Text), s.Cursor(s.CursorPointer)).
					Label("Snooze marked").OnClick(c.SnoozeMarked).
					Children(func() { ui.Text("Snooze") })
				ui.ButtonBase().Style(s.Padding(3, 8), s.Radius(6), s.Background(theme.Fill), s.FontSize(11.5), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer)).
					Label("Clear marks").OnClick(c.ClearMarks).
					Children(func() { ui.Text("Clear") })
			})
		})
		ui.List(keys, func(k string) string { return k }, func(k string, _ ui.ListRow) {
			if strings.HasPrefix(k, "g:") {
				ui.Row().Style(groupHead).Children(func() {
					ui.Text(func() string { return state.Get().headers[k].title }).Style(groupTitle, s.TextColor(theme.Text3))
					ui.Text(func() string { return strconv.Itoa(state.Get().headers[k].count) }).Style(groupCount, s.TextColor(theme.Text4))
				})
				return
			}
			c.agentRowView(k, state, sel)
		}).EstimatedRowHeight(76).MoveAnimation(theme.MotionListMove()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Label("Agents list").Children(func() {
			ui.Column().Style(s.Padding(24, 16), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Show(func() bool { return len(c.Rows.Get()) > 0 }, func() {
					ui.Text(func() string {
						if c.Filter.Get() == "needs" && c.Query.Get() == "" && c.NeedsCount.Get() == 0 {
							return "No agents need you. Press Escape to return."
						}
						return "No agents match."
					}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
					ui.ButtonBase().Style(newBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
						Label("Clear filters").OnClick(func() { c.Query.Set(""); c.Filter.Set("all") }).
						Children(func() { ui.Text("Clear filters") })
				}, func() {
					ui.Text("No agents are running.").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
				})
			})
		})
		ui.Row().Style(listFoot, s.BorderColor(theme.Line), s.Dynamic(func() s.Attr {
			if win.Get().Width > 0 && win.Get().Width < 860 {
				return s.Of(s.Padding(0, 6), s.Gap(2))
			}
			return s.Attr{}
		})).Children(func() {
			c.footerTab(icArchive, "Archive", "archive")
			ui.Box().Style(s.Grow(1))
			c.footerTab(icBoard, "Board", "board")
			c.footerTab(icMail, "Mail", "mail")
		})
	})
}

func (c *Controller) footerTab(ic *ui.SVG, label, mode string) {
	win := ui.Current().Size()
	ui.Row().Style(footBtn,
		s.Dynamic(func() s.Attr {
			if win.Get().Width > 0 && win.Get().Width < 860 {
				return s.Of(s.Padding(0, 5), s.Gap(3), s.FontSize(11))
			}
			return s.Attr{}
		}),
		s.Background(func() s.Color {
			if c.ViewMode.Get() == mode {
				return theme.NavActive()
			}
			return s.Transparent
		}),
		s.TextColor(func() s.Color {
			if c.ViewMode.Get() == mode {
				return theme.AccentText()
			}
			return theme.Text3()
		}),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text))).
		Focusable().Role(ui.RoleButton).Label(label).OnClick(func() { c.OpenViewMode(mode) }).Children(func() {
		ui.Icon(ic).Style(s.Width(13), s.Height(13))
		ui.Text(label)
	})
}

func sameListRow(a, b Row) bool {
	if !sameBoardRow(a, b) {
		return false
	}
	return a.StateAt == b.StateAt
}

func (c *Controller) agentRowView(key string, state *ui.Memo[listState], sel *ui.Selector[string]) {
	row := ui.NewMemoFunc(func() Row { return state.Get().row(key) }, sameListRow)
	chipState := ui.NewMemo(func() string {
		lbl, st := RowState(row.Get())
		return lbl + "|" + string(st)
	})
	ui.Row().Style(agentCard,
		s.Background(func() s.Color {
			if sel.Is(key) {
				return theme.SessionCard()
			}
			if slices.Contains(c.Marked.Get(), key) {
				return theme.AccentSoft()
			}
			return s.Transparent
		}),
		s.BorderColor(func() s.Color {
			if sel.Is(key) || slices.Contains(c.Marked.Get(), key) {
				return theme.AccentLine()
			}
			return s.Transparent
		}),
	).Focusable().Role(ui.RoleButton).Label(func() string { return row.Get().Name }).OnClick(func() { c.Select(key) }).Children(func() {
		ui.Box().Style(agentTile, s.Background(theme.AccentSoft)).Children(func() {
			ui.Icon(icSparkle).Style(s.Width(15), s.Height(15), s.TextColor(theme.AccentText))
		})
		ui.Column().Style(agentInfo).Children(func() {
			ui.Row().Style(agentNameRow).Children(func() {
				ui.Text(func() string { return row.Get().Name }).Style(agentName, s.TextColor(theme.Text))
				ui.Show(func() bool { return formatAge(row.Get().StateAt) != "" }, func() {
					ui.Text(func() string { return formatAge(row.Get().StateAt) }).Style(agentAge, s.TextColor(theme.Text4))
				})
			})
			ui.Row().Style(agentMeta).Children(func() {
				win := ui.Current().Size()
				meta := ui.NewMemo(func() [2]bool {
					r := row.Get()
					lbl, _ := RowState(r)
					avail := theme.ListPaneWidthFor(win.Get().Width) - 86
					showSess, showMach := fitAgentMeta(r.Session, r.Machine, lbl, r.Host != "", avail)
					return [2]bool{showSess, showMach}
				})
				ui.Show(func() bool { return meta.Get()[0] }, func() {
					ui.Text(func() string { return row.Get().Session }).Style(s.FontSize(11.5), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
					ui.Text("·").Style(s.FontSize(11.5), s.TextColor(theme.Text4), s.NoShrink(true))
				})
				ui.Show(func() bool { return meta.Get()[1] }, func() {
					ui.Icon(icServer).Style(s.Width(11), s.Height(11), s.TextColor(theme.Text3), s.NoShrink(true))
					ui.Text(func() string { return row.Get().Machine }).Style(s.FontSize(11.5), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
					ui.Text("·").Style(s.FontSize(11.5), s.TextColor(theme.Text4), s.NoShrink(true))
				})
				ui.DynamicOn(chipState.Get, func(string) {
					statusChip(row.Peek())
				})
			})
			ui.Text(func() string { return row.Get().Preview }).Style(agentPrev, s.TextColor(theme.Text2))
		})
	})
}

func statusChip(r Row) {
	lbl, st := RowState(r)
	switch {
	case st == proto.Failed:
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(icQuestion).Style(s.Width(12), s.Height(12), s.TextColor(theme.Err), s.NoShrink(true))
			ui.Text(lbl).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Err), s.SingleLine(true), s.NoShrink(true))
		})
	case st == proto.Waiting:
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(icQuestion).Style(s.Width(12), s.Height(12), s.TextColor(theme.Need), s.NoShrink(true))
			ui.Text(lbl).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Need), s.SingleLine(true), s.NoShrink(true))
		})
	case st == proto.Working:
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(icSpin).Style(s.Width(12), s.Height(12), s.TextColor(theme.AccentText), s.NoShrink(true))
			ui.Text(lbl).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.AccentText), s.SingleLine(true), s.NoShrink(true))
		})
	case lbl == "Done":
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(icCheck).Style(s.Width(12), s.Height(12), s.TextColor(theme.Ok), s.NoShrink(true))
			ui.Text(lbl).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Ok), s.SingleLine(true), s.NoShrink(true))
		})
	default:
		ui.Text(lbl).Style(s.FontSize(11.5), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
	}
}

func (c *Controller) detailColumn() {
	ui.Dynamic(func() {
		switch c.ViewMode.Get() {
		case "board":
			c.boardView()
			return
		case "mail":
			c.mailView()
			return
		case "archive":
			c.archiveView()
			return
		}
		ui.Column().Style(detailPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
			ui.DynamicOn(c.Selected.Get, func(string) {
				row, ok := c.selectedRowPeek()
				if !ok {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(14), s.Gap(8)).Children(func() {
						ui.Icon(icSparkle).Style(s.Width(28), s.Height(28), s.TextColor(theme.Text4))
						ui.Text(func() string {
							if len(c.Rows.Get()) == 0 {
								return "Conversations appear here when an agent starts."
							}
							return "Select an agent to view its conversation."
						}).Style(s.TextAlign(s.Center), s.FontSize(13.5), s.TextColor(theme.Text3))
					})
					return
				}
				c.detailHeader(row)
				c.tabsRow(row)
				ui.Show(c.SubagentsOpen, func() {
					ui.Column().Style(s.Margin(8, 28, 0, 28), s.Padding(10, 14), s.Gap(4), s.Radius(10),
						s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
							ui.Text("Subagents").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
							ui.ButtonBase().Style(s.Padding(2, 8), s.Radius(6), s.Background(theme.Fill), s.FontSize(11.5), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer)).
								Label("Hide subagents").OnClick(func() { c.SubagentsOpen.Set(false) }).
								Children(func() { ui.Text("Hide") })
						})
						ui.Text("No child subagents are active for "+row.Name+".").Style(s.FontSize(12), s.TextColor(theme.Text3))
					})
				})
				ui.Dynamic(func() {
					if c.ActiveTab.Get() == "artifacts" {
						c.artifactsArea(row)
						return
					}
					c.conversationArea(row)
				})
				c.composer(row)
			})
		})
	})
}

func fitAgentMeta(session, machine, status string, hasHost bool, avail float32) (showSession, showMachine bool) {
	textW := func(v string) float32 { return float32(len([]rune(v))) * 6.4 }
	used := textW(status) + 22
	if hasHost && machine != "" {
		mw := textW(machine) + 26
		if used+mw <= avail {
			showMachine = true
			used += mw
		}
	}
	if session != "" {
		sw := textW(session) + 12
		if used+sw <= avail {
			showSession = true
		}
	}
	return showSession, showMachine
}

func fitDetailSub(r Row, avail float32) string {
	textW := func(v string) float32 { return float32(len([]rune(v))) * 7.2 }
	ws := ""
	if r.Workspace > 0 {
		ws = "Workspace " + strconv.Itoa(r.Workspace)
	}
	full := []string{}
	if r.Session != "" {
		full = append(full, r.Session)
	}
	if ws != "" {
		full = append(full, ws)
	}
	if r.Machine != "" {
		full = append(full, r.Machine)
	}
	joined := strings.Join(full, " · ")
	if avail <= 0 || textW(joined) <= avail {
		return joined
	}
	noWS := []string{}
	if r.Session != "" {
		noWS = append(noWS, r.Session)
	}
	if r.Machine != "" {
		noWS = append(noWS, r.Machine)
	}
	joinedNoWS := strings.Join(noWS, " · ")
	if textW(joinedNoWS) <= avail {
		return joinedNoWS
	}
	if r.Machine != "" {
		return r.Machine
	}
	return r.Session
}

func (c *Controller) detailHeader(r Row) {
	win := ui.Current().Size()
	compactBtn := s.Dynamic(func() s.Attr {
		if win.Get().Width > 0 && win.Get().Width < 1040 {
			return s.Of(s.Height(28), s.Padding(0, 8), s.Gap(4), s.FontSize(11.5))
		}
		return s.Attr{}
	})
	ui.Row().Style(detailHead, s.Dynamic(func() s.Attr {
		if win.Get().Width > 0 && win.Get().Width < 1040 {
			return s.Of(s.Padding(12, 16, 10, 16), s.Gap(8))
		}
		return s.Attr{}
	})).Children(func() {
		ui.Box().Style(detailTile, s.Background(theme.AccentSoft)).Children(func() {
			ui.Icon(icSparkle).Style(s.Width(17), s.Height(17), s.TextColor(theme.AccentText))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(r.Name).Style(detailTitle, s.TextColor(theme.Text))
			ui.Text(func() string {
				w := win.Get().Width
				avail := float32(0)
				if w > 0 {
					avail = w - theme.SidebarWidthFor(w) - theme.ListPaneWidthFor(w) - 310
				}
				return fitDetailSub(r, avail)
			}).Style(detailSub, s.TextColor(theme.Text3))
		})
		if c.OnOpenPane != nil && r.Session != "" {
			ui.Row().Style(newBtn, compactBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Focusable().Role(ui.RoleButton).Label("Open pane").OnClick(func() {
				c.OnOpenPane(r)
			}).Children(func() {
				ui.Icon(icPrompt).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text2))
				ui.Text("Open pane")
			})
		}
		ui.Row().Style(newBtn, compactBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
			Focusable().Role(ui.RoleButton).Label("Review agent changes").OnClick(func() {
			if c.OnReview != nil {
				c.OnReview()
			}
		}).Children(func() {
			ui.Icon(icReview).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text2))
			ui.Text("Review")
		})
	})
}

func (c *Controller) tabsRow(row Row) {
	tabs := [][2]string{
		{"conversation", "Conversation"},
		{"changes", "Changes"},
		{"checkpoints", "Checkpoints"},
		{"artifacts", "Artifacts"},
	}
	win := ui.Current().Size()
	ui.Row().Style(tabsBar, s.BorderColor(theme.Line), s.Dynamic(func() s.Attr {
		w := win.Get().Width
		if w > 0 && w < 860 {
			return s.Of(s.Padding(0, 10), s.Gap(10))
		}
		if w > 0 && w < 1040 {
			return s.Of(s.Padding(0, 16), s.Gap(14))
		}
		return s.Attr{}
	})).Children(func() {
		for _, tb := range tabs {
			id, label := tb[0], tb[1]
			active := ui.NewMemo(func() bool { return c.ActiveTab.Get() == id })
			ui.Row().Style(tabItem,
				s.Dynamic(func() s.Attr {
					w := win.Get().Width
					if w > 0 && w < 860 {
						return s.FontSize(11.5)
					}
					if w > 0 && w < 1040 {
						return s.FontSize(12)
					}
					return s.Attr{}
				}),
				s.TextColor(func() s.Color {
					if active.Get() {
						return theme.Text()
					}
					return theme.Text3()
				}),
				s.BorderColor(func() s.Color {
					if active.Get() {
						return theme.Accent()
					}
					return s.Transparent
				}),
			).Focusable().Role(ui.RoleButton).Label(label).OnClick(func() {
				switch id {
				case "changes":
					if c.OnReview != nil {
						c.OnReview()
						return
					}
				case "checkpoints":
					if c.OnCheckpoints != nil {
						c.OnCheckpoints()
						return
					}
				case "artifacts":
					c.ActiveTab.Set("artifacts")
					c.LoadArtifacts(row)
					return
				}
				c.ActiveTab.Set(id)
			}).Children(func() {
				ui.Text(label)
				if id == "changes" {
					ui.Show(func() bool { return c.ChangesCount.Get() > 0 }, func() {
						theme.CountBadge(func() string { return strconv.Itoa(c.ChangesCount.Get()) }, theme.Fill2, theme.Text2)
					})
				}
			})
		}
	})
}

func mergeWorkBlocks(in []appui.Block) []appui.Block {
	out := make([]appui.Block, 0, len(in))
	for _, b := range in {
		isWork := b.Kind == appui.BlockWork || b.Kind == appui.BlockEdit
		if isWork && len(out) > 0 {
			prev := &out[len(out)-1]
			if prev.Kind == appui.BlockWork || prev.Kind == appui.BlockEdit {
				prev.Steps = append(prev.Steps, b.Steps...)
				continue
			}
		}
		if isWork {
			cp := b
			cp.Steps = append([]appui.Step(nil), b.Steps...)
			out = append(out, cp)
			continue
		}
		out = append(out, b)
	}
	return out
}

func sameBlock(a, b appui.Block) bool {
	return a.Key == b.Key && a.Signature == b.Signature && a.Kind == b.Kind && len(a.Steps) == len(b.Steps)
}

type convState struct {
	keys []string
	blks []appui.Block
	idx  map[string]int
}

func (cs convState) block(key string) appui.Block {
	if i, ok := cs.idx[key]; ok && i >= 0 && i < len(cs.blks) {
		return cs.blks[i]
	}
	return appui.Block{}
}

func (c *Controller) conversationArea(r Row) {
	merged := ui.NewMemoFunc(func() []appui.Block { return mergeWorkBlocks(c.Blocks.Get()) }, sameBlocks)
	state := ui.NewMemoFunc(func() convState {
		blks := merged.Get()
		idx := make(map[string]int, len(blks))
		keys := make([]string, 0, len(blks)+3)
		for i, b := range blks {
			k := b.Key
			if k == "" {
				k = "b:" + strconv.Itoa(i)
			}
			if _, dup := idx[k]; dup {
				k = k + "#" + strconv.Itoa(i)
			}
			idx[k] = i
			keys = append(keys, k)
		}
		cur, ok := c.SelectedRow()
		needsCard := ok && cur.Group == appui.GroupNeeds
		if len(blks) == 0 && !needsCard {
			keys = append(keys, "__preview__")
		}
		return convState{keys: keys, blks: blks, idx: idx}
	}, func(_, _ convState) bool { return false })
	keys := ui.NewMemoFunc(func() []string { return state.Get().keys }, slices.Equal)
	ui.List(keys, func(k string) string { return k }, func(k string, _ ui.ListRow) {
		switch k {
		case "__preview__":
			ui.Box().Style(s.Width(s.Fill), s.Padding(22, 28, 12, 28)).Children(func() {
				ui.Column().Style(msgBlock).Children(func() {
					ui.Row().Style(msgHead).Children(func() {
						ui.Text(harnessLabel(r.Harness)).Style(msgAuthor, s.TextColor(theme.Text))
						if ts := formatClock(r.StateAt); ts != "" {
							ui.Text(ts).Style(msgTime, s.TextColor(theme.Text4))
						}
					})
					ui.Text(r.Preview).Style(msgBody, s.TextColor(theme.Text2))
				})
			})
		default:
			blk := ui.NewMemoFunc(func() appui.Block { return state.Get().block(k) }, sameBlock)
			ui.Box().Style(s.Width(s.Fill), s.Padding(10, 28, 10, 28)).Children(func() {
				ui.Dynamic(func() {
					c.blockView(r, blk.Get())
				})
			})
		}
	}).EstimatedRowHeight(76).FollowEnd().Style(threadWrap, s.Padding(12, 0, 8, 0)).Label("Conversation")
	ui.Show(func() bool { return c.StatusText.Get() != "" }, func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(4, 28, 16, 28), theme.MotionAnswerStyle()).Children(func() {
			ui.Text(c.StatusText.Get).Style(s.FontSize(12), s.TextColor(func() s.Color {
				if c.StatusErr.Get() {
					return theme.Err()
				}
				return theme.Ok()
			}))
		})

	})
	ui.Show(func() bool { row, ok := c.SelectedRow(); return ok && row.Group == appui.GroupNeeds }, func() {
		win := ui.Current().Size()
		ui.ScrollView().Style(s.MaxHeight(s.Percent(70)), s.Width(s.Fill), s.Padding(16, 28, 16, 28), s.Dynamic(func() s.Attr {
			if win.Get().Width > 0 && win.Get().Width < 1040 {
				return s.Padding(10, 14, 10, 14)
			}
			return s.Attr{}
		}), theme.MotionAnswerStyle()).Children(func() {
			qKey := func() string {
				cur, ok := c.SelectedRow()
				if !ok || cur.Group != appui.GroupNeeds {
					return ""
				}
				return cur.Key + "\x00" + QuestionID(cur) + "\x00" + strings.Join(QuestionOptions(cur), "\x00")
			}
			ui.DynamicOn(qKey, func(k string) {
				if k == "" {
					return
				}
				cur, ok := c.selectedRowPeek()
				if !ok || cur.Group != appui.GroupNeeds {
					return
				}
				c.questionCard(cur, QuestionOptions(cur))
			})
		})

	})
}

func proseSpans(text, monoFont string) []ui.Span {
	if text == "" {
		return nil
	}
	codeStyle := s.Of(s.Font(monoFont), s.FontSize(13), s.TextColor(theme.AccentText()), s.Background(theme.Well()))
	var out []ui.Span
	rest := text
	for len(rest) > 0 {
		i := strings.IndexByte(rest, '`')
		if i < 0 {
			out = append(out, ui.Span{Text: rest})
			break
		}
		j := strings.IndexByte(rest[i+1:], '`')
		if j < 0 {
			out = append(out, ui.Span{Text: rest})
			break
		}
		if i > 0 {
			out = append(out, ui.Span{Text: rest[:i]})
		}
		out = append(out, ui.Span{Text: "\u2009" + rest[i+1:i+1+j] + "\u2009", Style: codeStyle})
		rest = rest[i+1+j+1:]
	}
	return out
}

func (c *Controller) blockView(r Row, b appui.Block) {
	switch b.Kind {
	case appui.BlockPrompt:
		ui.Column().Style(msgBlock).Children(func() {
			ui.Row().Style(msgHead).Children(func() {
				ui.Text("You").Style(msgAuthor, s.TextColor(theme.Text))
				if ts := formatClock(b.Entry.At); ts != "" {
					ui.Text(ts).Style(msgTime, s.TextColor(theme.Text3))
				}
			})
			ui.Spans(func() []ui.Span { return proseSpans(strings.TrimSpace(b.Entry.Text), c.MonoFont) }).Style(msgBody, s.TextColor(theme.Text))
		})
	case appui.BlockProse, appui.BlockPlan, appui.BlockNote:
		ui.Column().Style(msgBlock).Children(func() {
			ui.Row().Style(msgHead).Children(func() {
				ui.Text(harnessLabel(r.Harness)).Style(msgAuthor, s.TextColor(theme.AccentText))
				if ts := formatClock(b.Entry.At); ts != "" {
					ui.Text(ts).Style(msgTime, s.TextColor(theme.Text3))
				}
			})
			text := strings.TrimSpace(b.Entry.Text)
			if text == "" {
				text = strings.TrimSpace(b.Entry.Plan)
			}
			ui.Spans(func() []ui.Span { return proseSpans(text, c.MonoFont) }).Style(msgBody, s.TextColor(theme.Text2))
		})
	case appui.BlockWork, appui.BlockEdit:
		ui.Column().Style(workCard, s.Background(theme.Well), s.BorderColor(theme.Line)).Children(func() {
			for i := range b.Steps {
				step := b.Steps[i]
				stepView(step, i > 0, c.MonoFont)
			}
		})
	case appui.BlockError:
		ui.Column().Style(workCard, s.Background(theme.ErrSoft), s.BorderColor(theme.Err), s.Padding(12, 16)).Children(func() {
			ui.Text(strings.TrimSpace(b.Entry.Text)).Style(s.FontSize(13), s.TextColor(theme.Err))
		})
	}
}

func stepView(step appui.Step, divider bool, monoFont string) {
	borderAttr := s.Attr{}
	if divider {
		borderAttr = s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line))
	}
	ic := icFile
	low := strings.ToLower(step.Tool)
	switch {
	case strings.Contains(low, "edit") || strings.Contains(low, "write"):
		ic = icEdit
	case strings.Contains(low, "bash") || strings.Contains(low, "run") || strings.Contains(low, "shell"):
		ic = icPrompt
	}
	verb, target := step.Tool, ""
	switch {
	case step.Target != "":
		target = step.Target
	case step.Command != "":
		verb, target = "Run", step.Command
	case step.Description != "":
		target = step.Description
	case step.Text != "":
		target = step.Text
	}
	ui.Row().Style(workStepRow, borderAttr).Children(func() {
		ui.Icon(ic).Style(s.Width(15), s.Height(15), s.TextColor(theme.Text3), s.NoShrink(true))
		ui.Text(verb).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.NoShrink(true))
		ui.Text(target).Style(workStepCmd, s.Font(monoFont), s.TextColor(theme.Text))
		switch step.Status {
		case transcriptview.StatusError:
			ui.Text("Failed").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Err), s.NoShrink(true))
		case transcriptview.StatusRunning:
			ui.Text("Running").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.AccentText), s.NoShrink(true))
		default:
			if step.Diff != nil && (step.Diff.Added > 0 || step.Diff.Removed > 0) {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.NoShrink(true)).Children(func() {
					ui.Text("+"+strconv.Itoa(step.Diff.Added)).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.Font(monoFont), s.TextColor(theme.Ok))
					ui.Text("-"+strconv.Itoa(step.Diff.Removed)).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.Font(monoFont), s.TextColor(theme.Err))
				})
			} else if ic == icPrompt {
				ui.Text("Passed").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Ok), s.NoShrink(true))
			} else {
				ui.Icon(icCheck).Style(s.Width(15), s.Height(15), s.TextColor(theme.Ok), s.NoShrink(true))
			}
		}
	})
}

var digitKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

func (c *Controller) questionCard(r Row, opts []string) {
	shownID := QuestionID(r)
	shownOpts := append([]string(nil), opts...)
	c.mu.Lock()
	c.shownQuestionID = shownID
	c.mu.Unlock()
	question := r.Preview
	if r.Item != nil && strings.TrimSpace(r.Item.Summary) != "" {
		question = strings.TrimSpace(r.Item.Summary)
	} else if r.Prompt != nil && strings.TrimSpace(r.Prompt.Message) != "" {
		question = strings.TrimSpace(r.Prompt.Message)
	}
	armed := ui.NewSignal(false)
	stopArm := ui.Current().After(AskSettle, func() { armed.Set(true) })
	ui.OnCleanup(stopArm)

	multi := QuestionMultiChoice(r)
	freeText := QuestionAcceptsFreeText(r, shownOpts)

	ui.Column().Style(askCard, s.Background(theme.AskCard), s.BorderColor(theme.Line2)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(askBadge).Children(func() {
				ui.Icon(icQuestion).Style(s.Width(15), s.Height(15), s.TextColor(theme.Need))
				ui.Text("Needs you").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Need))
			})
			ui.Box().Style(s.Grow(1))
			if ts := formatClock(r.StateAt); ts != "" {
				ui.Text(ts).Style(s.FontSize(12), s.TextColor(theme.Text3), s.FontFeatures("tnum"))
			}
		})
		ui.Text(question).Style(askTitle, s.TextColor(theme.Text))
		if freeText {
			draft := ui.NewSignal("")
			sendFree := func() {
				if !armed.Peek() {
					return
				}
				txt := strings.TrimSpace(draft.Peek())
				if txt == "" {
					return
				}
				c.AnswerRowWithID(r.Key, shownID, txt, -1, nil)
			}
			in := ui.TextInputBase(draft).Placeholder("Write your answer…").OnSubmit(sendFree)
			in.Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 12), s.Radius(8), s.BorderWidth(1),
				s.Background(theme.Well), s.BorderColor(theme.Line2), s.Focused(s.BorderColor(s.Palette.Accent)),
				s.FontSize(13.5), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).Label("Answer text").FocusRing(false)
			ui.Row().Style(askFoot).Children(func() {
				ui.Text(func() string {
					if !armed.Get() {
						return "Ready in a moment."
					}
					return "Write your answer, then send it."
				}).Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				ui.Box().Style(s.Grow(1))
				ui.ButtonBase().Style(sendAnsBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk), s.Opacity(func() float32 {
					if !armed.Get() {
						return 0.65
					}
					return 1
				})).Label("Send answer").OnClick(sendFree).Children(func() {
					ui.Text("Send answer")
					ui.Text("↵").Style(s.Opacity(0.75))
				})
			})
			return
		}
		if len(shownOpts) == 0 {
			ui.Row().Style(askFoot).Children(func() {
				ui.ButtonBase().Style(sendAnsBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
					Label("Answer in the pane").
					OnClick(func() {
						if c.OnOpenPane != nil {
							c.OnOpenPane(r)
							return
						}
						c.Open.Set(false)
						if c.OnBack != nil {
							c.OnBack()
						}
					}).
					Children(func() {
						ui.Icon(icPrompt).Style(s.Width(14), s.Height(14), s.TextColor(theme.AccentInk))
						ui.Text("Answer in the pane")
					})
			})
			return
		}

		picked := ui.NewSignalFunc(map[int]bool{}, func(a, b map[int]bool) bool { return false })
		toggleMulti := func(idx int) {
			cur := picked.Peek()
			next := make(map[int]bool, len(cur)+1)
			for k, v := range cur {
				if v {
					next[k] = true
				}
			}
			next[idx] = !next[idx]
			picked.Set(next)
		}
		chooseOne := func(idx int, opt string) {
			if !armed.Peek() {
				return
			}
			c.SelectedOption.Set(idx)
			c.AnswerRowWithID(r.Key, shownID, opt, idx, nil)
		}

		for i, opt := range shownOpts {
			if i >= len(digitKeys) {
				break
			}
			idx, choice := i, opt
			ui.Shortcut(0, digitKeys[i], func() {
				if multi {
					toggleMulti(idx)
					return
				}
				chooseOne(idx, choice)
			})
		}

		ui.Row().Style(askOptRow, s.Opacity(func() float32 {
			if !multi && !armed.Get() {
				return 0.68
			}
			return 1
		})).Children(func() {
			for i, opt := range shownOpts {
				idx, choice := i, opt
				chosen := ui.NewMemo(func() bool {
					if multi {
						return picked.Get()[idx]
					}
					return c.SelectedOption.Get() == idx
				})
				label := OptionLabel(opt)
				ui.ButtonBase().Style(askOptCard,
					s.Background(func() s.Color {
						if chosen.Get() {
							return theme.SessionCard()
						}
						return theme.Pane()
					}),
					s.BorderColor(func() s.Color {
						if chosen.Get() {
							return theme.Accent()
						}
						return theme.Line2()
					}),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				).Label(label).OnClick(func() {
					if multi {
						toggleMulti(idx)
						return
					}
					chooseOne(idx, choice)
				}).Children(func() {
					ui.Box().Style(optKeyCap,
						s.Background(func() s.Color {
							if chosen.Get() {
								return theme.Accent()
							}
							return theme.AccentSoft()
						}),
						s.BorderColor(s.Transparent),
						s.TextColor(func() s.Color {
							if chosen.Get() {
								return theme.AccentInk()
							}
							return theme.AccentText()
						}),
					).Children(func() {
						ui.Text(strconv.Itoa(idx + 1))
					})
					ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color {
						if chosen.Get() {
							return theme.AccentText()
						}
						return theme.Text()
					}))
				})
			}
		})
		if multi {
			ui.Row().Style(askFoot).Children(func() {
				ui.Text(func() string {
					if !armed.Get() {
						return "Ready in a moment."
					}
					return "Select one or more options, then send."
				}).Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				ui.Box().Style(s.Grow(1))
				ui.ButtonBase().Style(sendAnsBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk), s.Opacity(func() float32 {
					if !armed.Get() {
						return 0.65
					}
					return 1
				})).Label("Send answer").OnClick(func() {
					if !armed.Peek() {
						return
					}
					sel := picked.Peek()
					var chosen []string
					for i, opt := range shownOpts {
						if sel[i] {
							chosen = append(chosen, opt)
						}
					}
					if len(chosen) == 0 {
						return
					}
					c.AnswerRowWithID(r.Key, shownID, strings.Join(chosen, ", "), -1, nil)
				}).Children(func() {
					ui.Text("Send answer")
					ui.Text("↵").Style(s.Opacity(0.75))
				})
			})
			return
		}
		ui.Row().Style(askFoot).Children(func() {
			ui.Text(func() string {
				if !armed.Get() {
					return "Ready in a moment."
				}
				return "Choose an answer or press its number key."
			}).Style(s.FontSize(12.5), s.TextColor(theme.Text3))
		})
	})
}

func (c *Controller) composer(r Row) {
	placeholder := "Reply to " + harnessLabel(r.Harness)
	win := ui.Current().Size()
	ui.Show(func() bool { return c.AttachOpen.Get() || len(c.Attachments.Get()) > 0 }, func() {
		ui.Column().Style(s.Margin(6, 28, 8, 28), s.Padding(10, 12), s.Gap(8), s.Radius(10),
			s.Dynamic(func() s.Attr {
				if win.Get().Width > 0 && win.Get().Width < 1180 {
					return s.Of(s.Margin(6, 16, 6, 16), s.Padding(8, 10), s.Gap(6))
				}
				return s.Attr{}
			}),
			s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				in := ui.TextInputBase(c.AttachDraft).Placeholder("File path to attach or @mention…").OnSubmit(func() { c.AddAttachment(c.AttachDraft.Peek()) })
				in.Style(s.Grow(1), s.MinWidth(160), s.Height(28), s.Padding(0, 8), s.Radius(6), s.BorderWidth(1),
					s.Background(theme.Pane), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)), s.FontSize(12.5), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).
					Label("Attachment path").FocusRing(false)
				ui.ButtonBase().Style(newBtn, s.Height(28), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
					Label("Attach file").OnClick(func() { c.AddAttachment(c.AttachDraft.Peek()) }).
					Children(func() { ui.Text("Attach") })
				ui.ButtonBase().Style(newBtn, s.Height(28), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.AccentText)).
					Label("Insert mention").OnClick(func() { c.InsertMention(c.AttachDraft.Peek()) }).
					Children(func() { ui.Text("@mention") })
			})
			ui.Dynamic(func() {
				sugs := c.MentionSuggestions.Get()
				if len(sugs) == 0 {
					return
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					for _, name := range sugs {
						fn := name
						ui.ButtonBase().Style(s.Height(22), s.Padding(0, 7), s.Radius(6), s.Background(theme.Fill), s.FontSize(11.5), s.TextColor(theme.AccentText), s.Cursor(s.CursorPointer)).
							Label("Mention " + fn).OnClick(func() { c.InsertMention(fn) }).
							Children(func() { ui.Text("@" + fn) })
					}
				})
			})
			ui.Dynamic(func() {
				atts := c.Attachments.Get()
				if len(atts) == 0 {
					return
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
					for _, p := range atts {
						fp := p
						ui.Row().Style(s.Height(24), s.Padding(0, 8), s.Gap(6), s.Radius(6), s.Background(theme.Fill), s.Align(s.Center)).Children(func() {
							ui.Text(fp).Style(s.FontSize(11.5), s.TextColor(theme.Text2))
							ui.Text("×").Style(s.FontSize(12), s.TextColor(theme.Text3), s.Cursor(s.CursorPointer)).
								Focusable().Role(ui.RoleButton).Label("Remove " + fp).OnClick(func() { c.RemoveAttachment(fp) })
						})
					}
				})
			})
		})
	})
	ui.Row().Style(composerBar, s.Background(theme.Well), s.BorderColor(theme.Line2), s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
		ui.Box().Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(s.Palette.SurfacePressed))).
			Focusable().Role(ui.RoleButton).Label("Attach file or mention").
			OnClick(func() { c.AttachOpen.Set(!c.AttachOpen.Peek()) }).
			Children(func() { ui.Icon(icPaperclip).Style(s.Width(16), s.Height(16), s.TextColor(theme.Text3)) })
		in := ui.TextInputBase(c.ReplyText).Placeholder(placeholder).OnSubmit(func() { c.SendReply(nil) })
		in.Style(composerIn, s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).Label(placeholder).FocusRing(false)
		ui.Watch(c.ReplyFocusSeq.Get, func(seq, prev int) {
			if seq > prev {
				in.Focus()
			}
		})
		ui.Box().Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(s.Palette.SurfacePressed))).
			Focusable().Role(ui.RoleButton).Label("Snooze agent").
			OnClick(func() { c.SnoozeRow(r.Key, 15*time.Minute) }).
			Children(func() { ui.Icon(icClock).Style(s.Width(16), s.Height(16), s.TextColor(theme.Text3)) })
		ui.Box().Style(sendCircle, s.Background(theme.Fill2), s.TextColor(theme.Text2),
			s.Hover(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))).
			Focusable().Role(ui.RoleButton).Label("Send reply").
			OnClick(func() { c.SendReply(nil) }).
			Children(func() { ui.Icon(icSend).Style(s.Width(14), s.Height(14)) })
	})
}
