package navigator

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const cardsPerRow = 3

var (
	backdrop = s.Of(s.Justify(s.Start), s.Align(s.Center), s.Padding(72, 0, 0, 0))
	panel    = s.Of(s.Width(980), s.MaxWidth(s.Percent(94)), s.Height(620), s.MaxHeight(s.Percent(82)), s.Radius(14), s.Overflow(s.Clip))
	bar      = s.Of(s.Direction(s.Horizontal), s.Height(46), s.Padding(0, 16), s.Gap(10), s.Align(s.Center), s.NoShrink(true))
	icon     = s.Of(s.Width(16), s.Height(16), s.NoShrink(true))
	query    = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.Height(30))
	chip     = s.Of(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Align(s.Center), s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.Cursor(s.CursorPointer))
	divider  = s.Of(s.Height(1), s.NoShrink(true))
	vdivider = s.Of(s.Width(1), s.NoShrink(true))
	body     = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch))
	listBox  = s.Of(s.Width(s.Percent(42)), s.MinWidth(300), s.NoShrink(true), s.MinHeight(0), s.Padding(6))
	empty    = s.Of(s.FontSize(13), s.Padding(18))
	headRow  = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Padding(8, 10, 2, 10), s.Gap(8), s.Align(s.Center))
	headText = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true))
	small    = s.Of(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(3))
	paneRow  = s.Of(s.Direction(s.Horizontal), s.Height(32), s.Gap(10), s.Align(s.Center), s.Radius(7), s.Cursor(s.CursorPointer))
	title    = s.Of(s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(48), s.Shrink(1))
	dot      = s.Of(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true))
	preview  = s.Of(s.Grow(1), s.MinWidth(0), s.Padding(14), s.Gap(10))
	pvHead   = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	pvTitle  = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	pvBox    = s.Of(s.Grow(1), s.MinHeight(0), s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1))
	cards    = s.Of(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(12), s.Padding(14))
	card     = s.Of(s.Width(300), s.Height(190), s.Radius(10), s.Overflow(s.Clip), s.Cursor(s.CursorPointer))
	cardHead = s.Of(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	cardBody = s.Of(s.Grow(1), s.MinHeight(0))
	cardFoot = s.Of(s.FontSize(11), s.Padding(4, 10), s.SingleLine(true), s.Ellipsis("…"), s.NoShrink(true))
	more     = s.Of(s.FontSize(12), s.Width(s.Fill))
	scroll   = s.Of(s.Grow(1), s.MinHeight(0))
)

// View draws the navigator while it is open.
func (n *Navigator) View() {
	ui.DialogBase(n.open, func(back, p ui.Element) {
		back.Style(backdrop, theme.MotionScrimStyle(), s.Background(s.RGBA(0, 0, 0, 0.35)))
		label := locales.NavLabel()
		if n.scope != "" {
			label = locales.NavSessionLabel()
		}
		p.Style(panel, s.Background(theme.Raised), theme.MotionSheetStyle()).Label(label)
		rows := ui.NewMemoFunc(n.Rows, slices.Equal)
		ui.Effect(func() {
			rs := rows.Get()
			if !slices.ContainsFunc(rs, func(r Row) bool { return r.Key == n.chosen.Peek() && !r.Head }) {
				n.chosen.Set(firstPane(rs))
			}
		})
		var list *ui.ListElement[Row, string]
		reveal := func() {
			if list == nil {
				return
			}
			if i := slices.IndexFunc(rows.Peek(), func(r Row) bool { return r.Key == n.chosen.Peek() }); i >= 0 {
				list.ScrollTo(i, s.Center)
			}
		}
		move := func(d int) {
			n.chosen.Set(step(rows.Peek(), n.chosen.Peek(), d))
			reveal()
		}
		choose := func() {
			for _, r := range rows.Peek() {
				if r.Key == n.chosen.Peek() {
					n.jump(r)
					return
				}
			}
		}
		ui.Row().Style(bar).Children(func() {
			ui.Icon(searchIcon).Style(icon, s.TextColor(theme.Text3))
			ui.TextInputBase(n.query).Placeholder(label).OnSubmit(choose).Label(label).Style(query, s.TextColor(theme.Text)).
				OnKey(func(ev ui.KeyEvent) bool {
					rowStep := 1
					cardsOn := n.layout.Peek() == config.NavigatorLayoutCards
					if cardsOn {
						rowStep = cardsPerRow
					}
					switch {
					case ev.Key == ui.KeyDown, ev.Key == ui.KeyN && ev.Mods == ui.Ctrl:
						move(rowStep)
					case ev.Key == ui.KeyUp, ev.Key == ui.KeyP && ev.Mods == ui.Ctrl:
						move(-rowStep)
					case cardsOn && ev.Key == ui.KeyRight:
						move(1)
					case cardsOn && ev.Key == ui.KeyLeft:
						move(-1)
					case ev.Key == ui.KeyTab:
						ls := config.NavigatorLayouts
						n.layout.Set(ls[(slices.Index(ls, n.layout.Peek())+1)%len(ls)])
					case ev.Key == ui.KeyEscape:
						n.open.Set(false)
					default:
						return false
					}
					return true
				}).AutoFocus()
			for _, l := range config.NavigatorLayouts {
				on := ui.NewMemo(func() bool { return n.layout.Get() == l })
				ui.Row().Style(chip,
					s.Background(func() s.Color {
						if on.Get() {
							return theme.AccentSoft()
						}
						return s.Transparent
					}),
					s.TextColor(func() s.Color {
						if on.Get() {
							return theme.AccentText()
						}
						return theme.Text3()
					}),
				).Focusable().Role(ui.RoleButton).Label(layoutName(l)).Tooltip(locales.NavLayoutTip()).
					OnClick(func() { n.layout.Set(l) }).
					Children(func() { ui.Text(layoutName(l)) })
			}
		})
		ui.Box().Style(divider, s.Background(theme.Line))
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text(locales.NavNoPanes()).Style(empty, s.TextColor(theme.Text4))
		})
		sel := ui.NewSelector[string](n.chosen)
		ui.DynamicOn(func() bool { return n.layout.Get() == config.NavigatorLayoutCards }, func(isCards bool) {
			if isCards {
				n.cardsView(rows, sel)
				return
			}
			ui.Row().Style(body).Hidden(func() bool { return len(rows.Get()) == 0 }).Children(func() {
				ui.Column().Style(listBox).Children(func() {
					list = ui.List(rows, func(r Row) string { return r.Key }, func(r Row, _ ui.ListRow) {
						n.row(r, sel)
					}).RowLabel(func(r Row) string { return r.Title }).Style(scroll)
				})
				ui.Box().Style(vdivider, s.Background(theme.Line))
				n.previewView(rows)
			})
			ui.OnCleanup(func() { list = nil })
		})
	})
}

func (n *Navigator) row(r Row, sel *ui.Selector[string]) {
	if r.Head {
		ui.Row().Style(headRow).Children(func() {
			ui.Text(r.Title).Style(headText, s.TextColor(theme.Text2))
			ui.Text(r.Detail).Style(small, s.TextColor(theme.Text4))
		})
		return
	}
	pad := 10.0
	if r.Indented {
		pad = 22
	}
	hovered := ui.NewSignal(false)
	ui.Row().Style(paneRow, s.Padding(0, 10, 0, float32(pad)), s.Background(func() s.Color {
		switch {
		case sel.Is(r.Key):
			return theme.AccentSoft()
		case hovered.Get():
			return theme.Fill()
		}
		return s.Transparent
	})).Label(r.Title).OnHover(hovered.Set).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerPress {
				return
			}
			if ev.Clicks >= 2 || n.chosen.Peek() == r.Key {
				n.jump(r)
				return
			}
			n.chosen.Set(r.Key)
		}).
		Children(func() {
			ui.Icon(promptIcon).Style(icon, s.Width(14), s.Height(14), s.TextColor(theme.Text3))
			ui.Text(r.Title).Style(title, s.TextColor(theme.Text))
			ui.Text(r.Detail).Style(small, s.TextColor(theme.Text4))
			ui.Box().Style(s.Grow(1))
			if c, ok := statusColor(r.Status); ok {
				ui.Box().Style(dot, s.Background(c)).Label(statusWord(r.Status))
			}
		})
}

func (n *Navigator) previewView(rows *ui.Memo[[]Row]) {
	cur := ui.NewMemo(func() Row {
		for _, r := range rows.Get() {
			if r.Key == n.chosen.Get() {
				return r
			}
		}
		return Row{}
	})
	ui.Column().Style(preview).Children(func() {
		ui.Row().Style(pvHead).Children(func() {
			ui.Text(func() string { return cur.Get().Title }).Style(pvTitle, s.TextColor(theme.Text))
			ui.Text(func() string { return cur.Get().Detail }).Style(small, s.TextColor(theme.Text4))
		})
		ui.DynamicOn(func() string { return cur.Get().Key }, func(string) {
			r := cur.Peek()
			if r.Pane == "" {
				return
			}
			ui.Column().Style(pvBox, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
				if n.o.Preview != nil {
					n.o.Preview(r.Session, r.Pane)
				}
			})
		})
	})
}

func (n *Navigator) cardsView(rows *ui.Memo[[]Row], sel *ui.Selector[string]) {
	panes := ui.NewMemoFunc(func() []Row {
		var out []Row
		for _, r := range rows.Get() {
			if !r.Head {
				out = append(out, r)
			}
		}
		return out
	}, slices.Equal)
	shown := ui.NewMemoFunc(func() []Row { return panes.Get()[:min(len(panes.Get()), CardsMax)] }, slices.Equal)
	ui.ScrollView().Style(scroll).Children(func() {
		ui.Row().Style(cards).Children(func() {
			ui.For(shown, func(r Row) string { return r.Key }, func(r Row) {
				ui.Column().Style(card, s.Background(theme.Pane), s.BorderWidth(1.5), s.BorderColor(func() s.Color {
					if sel.Is(r.Key) {
						return theme.Accent()
					}
					return theme.Line()
				})).Focusable().Role(ui.RoleButton).Label(r.Title).
					OnClick(func() { n.jump(r) }).
					Children(func() {
						ui.Row().Style(cardHead).Children(func() {
							if c, ok := statusColor(r.Status); ok {
								ui.Box().Style(dot, s.Background(c)).Label(statusWord(r.Status))
							}
							ui.Text(r.Title).Style(title, s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
						})
						ui.Column().Style(cardBody).Children(func() {
							if n.o.Preview != nil {
								n.o.Preview(r.Session, r.Pane)
							}
						})
						ui.Text(r.Detail).Style(cardFoot, s.TextColor(theme.Text4))
					})
			})
			ui.Show(func() bool { return len(panes.Get()) > CardsMax }, func() {
				ui.Text(func() string { return locales.NavMoreCards(len(panes.Get()) - CardsMax) }).Style(more, s.TextColor(theme.Text4))
			})
		})
	})
}

func statusColor(st proto.Status) (s.Color, bool) {
	switch st {
	case proto.Waiting:
		return theme.Need(), true
	case proto.Working:
		return theme.Work(), true
	case proto.Failed:
		return theme.Err(), true
	}
	return s.Transparent, false
}

func statusWord(st proto.Status) string {
	switch st {
	case proto.Waiting:
		return locales.StatusNeedsYou()
	case proto.Working:
		return locales.StatusWorking()
	case proto.Failed:
		return locales.StatusFailed()
	}
	return ""
}

var (
	searchIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>`))
	promptIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m5 7 5 5-5 5M12 17h7"/></svg>`))
)
