package keys

import (
	"slices"
	"strconv"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var (
	raised = s.LightDark(s.Hex("#ffffff"), s.Hex("#222230"))
	line2  = s.LightDark(s.Hex("#191924").Alpha(0.14), s.Hex("#ffffff").Alpha(0.12))
	fill   = s.LightDark(s.Hex("#191924").Alpha(0.05), s.Hex("#ffffff").Alpha(0.06))
	text1  = s.LightDark(s.Hex("#191924"), s.Hex("#eeeef2"))
	text2  = s.LightDark(s.Hex("#545460"), s.Hex("#b3b3c0"))
	text3  = s.LightDark(s.Hex("#6d6d79"), s.Hex("#878896"))
	lift   = s.BoxShadow{Y: 2, Blur: 6, Color: s.LightDark(s.RGBA(0, 0, 0, 0.14), s.Transparent)}
)

var (
	cardStyle = s.Of(s.Position(s.Absolute), s.Right(20), s.Bottom(20), s.MaxHeight(s.Percent(90)), s.Overflow(s.Clip), s.Padding(14, 16), s.Gap(10),
		s.Radius(12), s.Background(raised), s.BorderWidth(1), s.BorderColor(line2), s.Shadow(lift))
	headStyle  = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	titleStyle = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(text1))
	colsStyle  = s.Of(s.Direction(s.Horizontal), s.Gap(22), s.Align(s.Start))
	colStyle   = s.Of(s.Gap(10))
	groupStyle = s.Of(s.Gap(2))
	groupTitle = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(text3), s.Margin(0, 0, 2, 0))
	rowStyle   = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	capCell    = s.Of(s.Direction(s.Horizontal), s.NoShrink(true))
	capStyle   = s.Of(s.Direction(s.Horizontal), s.Height(18), s.MinWidth(18), s.Padding(0, 5), s.Radius(5),
		s.Background(fill), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	capText  = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(text2), s.SingleLine(true))
	descText = s.Of(s.FontSize(12), s.TextColor(text2), s.SingleLine(true))
	footText = s.Of(s.FontSize(11), s.TextColor(text3))
	catcher  = s.Of(s.Position(s.Absolute), s.Width(0), s.Height(0))
)

// Card shows the which-key card: the keys the router reads next, after
// CardDelay, at once in a menu. Make it once, in the window's root. It
// also takes the leader and the keys after it while no pane has the
// focus.
func Card(r *Router) {
	c := ui.Current()
	if mods, key, ok := Chord(r.leader); ok {
		ui.Shortcut(mods, key, func() {
			if !r.live() {
				r.arm("")
			}
		})
	}
	if reg := r.Registry(); reg != nil {
		for _, act := range []string{
			"switch_workspace_1", "switch_workspace_2", "switch_workspace_3",
			"switch_workspace_4", "switch_workspace_5", "switch_workspace_6",
			"switch_workspace_7", "switch_workspace_8", "switch_workspace_9",
			"next_workspace", "prev_workspace",
		} {
			action := act
			for _, raw := range reg.Keys(config.TableGUI, action) {
				if mods, key, ok := Chord(config.ResolveMod(raw)); ok {
					ui.Shortcut(mods, key, func() {
						if !r.live() {
							r.Do(action, "")
						}
					})
				}
			}
		}
	}
	ui.Show(func() bool { return r.Armed.Get() && r.at.Get() == "" }, func() {
		ui.Box().Style(catcher).Label(locales.KeysMenuPrefix()).TabStop(false).
			OnKey(func(k ui.KeyEvent) bool {
				r.WindowKey(k.Mods, k.Key)
				return true
			}).Focus()
	})
	due := ui.NewSignal(false)
	var stop func()
	ui.Watch(r.Armed.Get, func(on, _ bool) {
		if stop != nil {
			stop()
			stop = nil
		}
		due.Set(false)
		if on {
			stop = c.After(CardDelay, func() { stop = nil; due.Set(true) })
		}
	})
	shown := ui.NewMemo(func() bool {
		if !r.Armed.Get() || r.Repeating.Get() {
			return false
		}
		menu := r.Menu.Get()
		if menu == "labels" || !r.whichKey && r.at.Get() != "" {
			return false
		}
		return menu != "" || due.Get()
	})
	ui.Show(shown, func() {
		ui.Column().Style(cardStyle).Label(locales.KeysMenuPrefix()).Children(func() {
			ui.Dynamic(func() { r.cardBody(r.Menu.Get()) })
		})
	})
}

func keyCap(k string) {
	ui.Row().Style(capStyle).Children(func() {
		ui.Text(k).Style(capText)
	})
}

func (r *Router) cardBody(menu string) {
	groups := r.groups(menu)
	ui.Row().Style(headStyle).Children(func() {
		keyCap(Label(r.leader))
		ui.Text(r.menuTitle(menu)).Style(titleStyle)
	})
	cols := 1
	switch {
	case len(groups) >= 6:
		cols = 4
	case len(groups) > 2:
		cols = 3
	}
	in := balance(groups, cols)
	ui.Row().Style(colsStyle).Children(func() {
		for col := range cols {
			keyWidth := capWidth(groups, in, col)
			ui.Column().Key("col" + strconv.Itoa(col)).Style(colStyle).Children(func() {
				for i, g := range groups {
					if in[i] != col {
						continue
					}
					ui.Column().Style(groupStyle).Children(func() {
						if g.Title != "" {
							ui.Text(g.Title).Style(groupTitle)
						}
						for _, b := range g.Bindings {
							desc := b.Description
							if b.Submenu {
								desc += " …"
							}
							ui.Row().Style(rowStyle).Children(func() {
								ui.Row().Style(capCell, s.Width(keyWidth)).Children(func() { keyCap(b.Key) })
								ui.Text(desc).Style(descText)
							})
						}
					})
				}
			})
		}
	})
	ui.Text(locales.KeysEscape()).Style(footText)
}

func capWidth(groups []config.KeybindingGroup, in []int, col int) float32 {
	w := float32(28)
	for i, g := range groups {
		if in[i] != col {
			continue
		}
		for _, b := range g.Bindings {
			if n := utf8.RuneCountInString(b.Key); n > 2 {
				w = max(w, float32(n)*7.5+12)
			}
		}
	}
	return w
}

func balance(groups []config.KeybindingGroup, cols int) []int {
	order := make([]int, len(groups))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return len(groups[b].Bindings) - len(groups[a].Bindings) })
	in := make([]int, len(groups))
	rows := make([]int, cols)
	for _, i := range order {
		col := 0
		for c := range rows {
			if rows[c] < rows[col] {
				col = c
			}
		}
		in[i] = col
		rows[col] += len(groups[i].Bindings) + 2
	}
	return in
}
