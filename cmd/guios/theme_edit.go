package main

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const themeColourCount = 20

var themeEditGen atomic.Uint64

type themeEdit struct {
	open    bool
	dark    bool
	fresh   bool
	draft   *theme.Draft
	base    [themeColourCount]string
	cols    [themeColourCount]ui.Color
	hex     [themeColourCount]string
	id      string
	notice  string
	replace bool
}

func uiHex(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func validHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range strings.ToLower(s[1:]) {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func draftColours(d *theme.Draft) ([themeColourCount]string, error) {
	var out [themeColourCount]string
	t, _, err := d.Resolve()
	if err != nil {
		return out, err
	}
	for i := range out {
		if c := theme.ColourOf(t, i); c != nil {
			out[i] = strings.ToLower(c.Hex())
		}
	}
	return out, nil
}

func (a *App) editTheme(dark bool) {
	id := themeID(a.set.LightTheme, false)
	if dark {
		id = themeID(a.set.DarkTheme, true)
	}
	a.openSettings("appearance")
	te := &a.ss.te
	*te = themeEdit{dark: dark}
	if id == "" || id == theme.OmarchyID {
		te.notice = locales.ThemeEditNone()
		te.open = true
		return
	}
	var d *theme.Draft
	var err error
	if yours, _ := theme.ThemeFileOf(id); yours {
		d, err = theme.DraftOf(id)
	} else {
		d, err = theme.NewDraft(id)
		te.fresh = true
	}
	if err != nil {
		a.ss.toast = locales.ThemeEditFailed(err.Error())
		return
	}
	now, err := draftColours(d)
	if err != nil {
		a.ss.toast = locales.ThemeEditFailed(err.Error())
		return
	}
	base, err := draftColours(&theme.Draft{ID: d.ID, Base: d.Base})
	if err != nil {
		base = now
	}
	te.open, te.draft, te.base, te.id = true, d, base, d.ID
	for i, h := range now {
		te.hex[i] = h
		te.cols[i] = ui.Hex(h)
	}
}

func (a *App) themeEditTerm() *look {
	te := &a.ss.te
	th := swatchTheme(te.draft.Base)
	if th == nil {
		return previewLook("", te.dark)
	}
	t := *th
	t.Foreground, t.Background, t.Selection, t.Cursor = te.cols[0], te.cols[1], te.cols[2].Alpha(0.5), te.cols[3]
	for i := range 16 {
		t.Palette[i] = te.cols[4+i]
	}
	return ghosttyLook(&t)
}

var themeColourLabels = []func() string{
	locales.ThemeEditText, locales.ThemeEditBackground, locales.ThemeEditSelection, locales.ThemeEditCursor,
}

func themeSlotName(i int) string {
	names := []func() string{locales.ColourBlack, locales.ColourRed, locales.ColourGreen, locales.ColourYellow,
		locales.ColourBlue, locales.ColourMagenta, locales.ColourCyan, locales.ColourWhite}
	if i < 8 {
		return names[i]()
	}
	return locales.ColourBright(strings.ToLower(names[i-8]()))
}

func (a *App) themeEditor(c *ui.Context, pal *palette) {
	te := &a.ss.te
	if te.draft == nil {
		settingsGroup(c, pal, locales.ThemeEditTitle(), "", func() {
			settingRow(c, pal, te.notice, "", func() {
				if button(c, "te-close", locales.ThemeEditCancel(), "", false, pal) {
					*te = themeEdit{}
				}
			})
		})
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		groupTitle(c, pal, locales.ThemeEditTitle())
		ui.Spacer(c)
		if button(c, "te-cancel", locales.ThemeEditCancel(), "", false, pal) {
			*te = themeEdit{}
			return
		}
		label := locales.ThemeEditSave()
		if te.replace {
			label = locales.ThemeEditSaveAnyway()
		}
		if button(c, "te-save", label, "", true, pal) {
			a.saveThemeEdit()
		}
	})
	if te.draft == nil {
		return
	}
	if te.notice != "" {
		ui.Text(c, te.notice).FontSize(fsSmall).TextColor(pal.attnText).Padding(0, 4).LineHeight(1.4)
	}
	settingsGroup(c, pal, "", "", func() {
		settingRowWith(c, pal, locales.ThemeEditName(), func() {
			detail := locales.ThemeEditBase(themeName(te.draft.Base))
			if te.fresh {
				detail += " " + locales.ThemeEditNameDetail()
			}
			ui.Text(c, detail).FontSize(fsSmall).TextColor(pal.textMuted).LineHeight(1.4)
			a.themePreview(c, a.themeEditTerm())
		}, func() {
			if te.fresh {
				textField(c, "te-id", &te.id, te.draft.ID, 200, pal)
				return
			}
			ui.Text(c, themeName(te.draft.ID)).FontSize(fsBody).TextColor(pal.textMuted).SingleLine()
		})
	})
	settingsGroup(c, pal, locales.ThemeEditTerminal(), "", func() {
		for i, label := range themeColourLabels {
			settingRow(c, pal, label(), "", func() { a.colourControl(c, pal, i, label()) })
		}
	})
	settingsGroup(c, pal, locales.ThemeEditColours(), "", func() {
		for row, label := range []func() string{locales.ThemeEditNormal, locales.ThemeEditBright} {
			settingRow(c, pal, label(), "", func() {
				ui.Row(c).Gap(4).Children(func() {
					for n := range 8 {
						i := 4 + row*8 + n
						well := ui.ColorWell(c.Key("te-well-"+itoa(i)), &te.cols[i]).Label(themeSlotName(row*8 + n))
						if well.Changed() {
							te.hex[i] = uiHex(te.cols[i])
						}
					}
				})
			})
		}
	})
}

func (a *App) colourControl(c *ui.Context, pal *palette, i int, label string) {
	te := &a.ss.te
	well := ui.ColorWell(c.Key("te-well-"+itoa(i)), &te.cols[i]).Label(label)
	if well.Changed() {
		te.hex[i] = uiHex(te.cols[i])
	}
	in := textField(c, "te-hex-"+itoa(i), &te.hex[i], "#rrggbb", 96, pal)
	in.OnChange(func() {
		h := strings.ToLower(strings.TrimSpace(te.hex[i]))
		if validHex(h) {
			te.cols[i] = ui.Hex(h)
			te.notice = ""
		}
	})
	in.OnSubmit(func() {
		h := strings.ToLower(strings.TrimSpace(te.hex[i]))
		if !validHex(h) {
			te.notice = locales.ThemeEditBadHex(te.hex[i])
			te.hex[i] = uiHex(te.cols[i])
		}
	})
}

func (a *App) saveThemeEdit() {
	te := &a.ss.te
	d := te.draft
	if te.fresh {
		d.ID = strings.TrimSpace(te.id)
	}
	for i := range te.cols {
		h := uiHex(te.cols[i])
		if h == te.base[i] {
			h = ""
		}
		d.Colours[i] = h
	}
	save := d.Save
	if te.replace {
		save = d.SaveOver
	}
	if _, err := save(); err != nil {
		if errors.Is(err, theme.ErrChangedOnDisk) {
			te.replace, te.notice = true, locales.ThemeEditChangedOnDisk()
			return
		}
		te.notice = locales.ThemeEditFailed(err.Error())
		return
	}
	themeEditGen.Add(1)
	slot := &a.set.LightTheme
	if te.dark {
		slot = &a.set.DarkTheme
	}
	*slot = tuiosThemeName
	a.shareTheme(d.ID, te.dark)
	a.ss.toast = locales.ThemeEditSaved(themeName(d.ID))
	*te = themeEdit{}
}
