package main

import (
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func (a *App) themeGroup(c *ui.Context, pal *palette) {
	if a.ss.te.open {
		a.themeEditor(c, pal)
		return
	}
	themes := theme.AvailableThemes()
	detail := locales.SetColorsDetail()
	if runtime.GOOS == "linux" {
		detail += locales.SetColorsOmarchy()
	}
	settingsGroup(c, pal, locales.SetBackground(), detail, func() {
		for _, dark := range []bool{false, true} {
			a.themeRow(c, pal, themes, dark)
		}
	})
}

func (a *App) themeRow(c *ui.Context, pal *palette, themes []string, dark bool) {
	slot, key, label := &a.set.LightTheme, "theme-light", locales.SetLightWindows()
	if dark {
		slot, key, label = &a.set.DarkTheme, "theme-dark", locales.SetDarkWindows()
	}
	same := locales.SetThemeSameAsTuios()
	tuiosID := tuiosThemeID(dark)
	pinned := tuiosThemeExists(*slot)
	value, options := tuiosID, themesFor(themes, dark)
	switch {
	case pinned:
		value, options = *slot, append([]string{same}, options...)
	case tuiosID == "":
		value = same
	}
	shown := value
	if m := a.ss.menus[key]; m != nil && m.open && m.lit != "" {
		shown = m.lit
	}
	id := shown
	if shown == same {
		id = tuiosID
	}
	detail := locales.SetThemeShared()
	switch {
	case pinned:
		detail = locales.SetThemeOwn()
	case tuiosID == "":
		detail = locales.SetThemeFollowsNone()
	}
	if a.ss.menus == nil {
		a.ss.menus = map[string]*searchMenu{}
	}
	if a.ss.menus[key] == nil {
		a.ss.menus[key] = &searchMenu{}
	}
	m := a.ss.menus[key]
	m.label = func(o string) string {
		if o == same {
			return o
		}
		return themeName(o)
	}
	m.lead = themeSwatches
	settingRowWith(c, pal, label, func() {
		ui.Text(c, detail).FontSize(fsSmall).TextColor(pal.textMuted).LineHeight(1.4)
		a.themePreview(c, previewLook(id, dark))
	}, func() {
		a.searchPopup(c, key, value, options, 240, nil, pal, func(v string) {
			*slot = tuiosThemeName
			if v != same {
				a.shareTheme(v, dark)
			}
		})
		if smallButton(c, key+"-edit", locales.ThemeEdit(), false, pal) {
			a.editTheme(dark)
		}
	})
}

func (a *App) themePreview(c *ui.Context, l *look) {
	lp, th := l.pal, l.term
	mono := a.termFamily()
	tile := raised(ui.Box(c).Size(232, 112).Radius(rCard).Margin(6, 0, 2, 0), lp).Clip()
	tile.LinearGradient(l.base)
	tile.Children(func() {
		ui.Column(c).Absolute().Top(10).Left(8).Width(64).Gap(2).Children(func() {
			ui.Box(c).Radius(rChip).Padding(2, 5).Background(lp.rowSelected).Children(func() {
				ui.Text(c, "main").FontSize(fsCaption).FontWeight(wSemibold).TextColor(lp.text).SingleLine()
			})
			ui.Text(c, "~/dev").FontSize(fsCaption).TextColor(lp.textMuted).Padding(2, 5).SingleLine()
			ui.Text(c, "2m").FontSize(fsCaption).TextColor(lp.textFaint).Padding(2, 5).SingleLine()
			ui.Box(c).Size(6, 6).Radius(3).Margin(4, 5, 0, 5).Background(lp.accent)
		})
		ui.Column(c).Absolute().Top(8).Left(78).Right(8).Bottom(8).Radius(rControl).Background(th.Background).
			Padding(7, 8).Gap(3).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "~").Font(mono).FontSize(fsCaption).TextColor(th.Palette[4])
				ui.Text(c, "$\u00a0ls").Font(mono).FontSize(fsCaption).TextColor(th.Foreground)
				ui.Box(c).Size(6, 12).Radius(1).Background(th.Cursor)
			})
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, "src/").Font(mono).FontSize(fsCaption).TextColor(th.Palette[4])
				ui.Text(c, "go.mod").Font(mono).FontSize(fsCaption).TextColor(th.Foreground)
				ui.Text(c, "ok").Font(mono).FontSize(fsCaption).TextColor(th.Palette[2])
				ui.Text(c, "err").Font(mono).FontSize(fsCaption).TextColor(th.Palette[1])
			})
			ui.Box(c).Grow(1)
			for row := range 2 {
				ui.Row(c).Gap(3).Children(func() {
					for i := range 8 {
						ui.Box(c).Size(9, 9).Radius(2).Background(th.Palette[row*8+i])
					}
				})
			}
		})
	})
}

func themesFor(themes []string, dark bool) []string {
	out := make([]string, 0, len(themes))
	for _, pass := range []bool{true, false} {
		for _, id := range themes {
			if d, ok := theme.ThemeIsDark(id); (ok && d == dark) == pass {
				out = append(out, id)
			}
		}
	}
	return out
}

func themeSwatches(c *ui.Context, id string) {
	th := swatchTheme(id)
	if th == nil {
		ui.Box(c).Size(4*10+3*2, 10).Shrink(0)
		return
	}
	ui.Row(c).Gap(2).Shrink(0).Children(func() {
		for _, col := range []ui.Color{th.Background, th.Foreground, th.Cursor, th.Palette[1]} {
			ui.Box(c).Size(10, 10).Radius(2).Background(col).InsetShadow(0, 0, 0, 1, ui.RGBA(128, 128, 128, 0.35))
		}
	})
}

func themeName(id string) string {
	n := theme.DisplayName(id)
	if strings.ToLower(n) != n || strings.Contains(n, " ") {
		return n
	}
	words := strings.FieldsFunc(n, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	if len(words) == 0 {
		return n
	}
	return strings.Join(words, " ")
}
