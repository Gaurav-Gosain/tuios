package settings

import (
	"errors"
	"fmt"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	tt "github.com/Gaurav-Gosain/tuios/internal/theme"
)

// Colours is how many colours the theme editor edits: text, background,
// selection, cursor, and the 16 of the palette.
const Colours = 20

type themeEdit struct {
	open    *ui.Signal[bool]
	notice  *ui.Signal[string]
	id      *ui.Signal[string]
	replace *ui.Signal[bool]
	cols    [Colours]*ui.Signal[s.Color]
	hex     [Colours]*ui.Signal[string]
	draft   *tt.Draft
	base    [Colours]string
	dark    bool
	fresh   bool
}

func newThemeEdit() *themeEdit {
	e := &themeEdit{open: ui.NewSignal(false), notice: ui.NewSignal(""), id: ui.NewSignal(""), replace: ui.NewSignal(false)}
	for i := range Colours {
		e.cols[i] = ui.NewSignal(s.Color{})
		e.hex[i] = ui.NewSignal("")
	}
	return e
}

func hexOf(c s.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func parseHex(h string) (s.Color, bool) {
	h = strings.ToLower(strings.TrimSpace(h))
	if len(h) != 7 || h[0] != '#' {
		return s.Color{}, false
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(h, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return s.Color{}, false
	}
	return s.RGB(r, g, b), true
}

func draftColours(d *tt.Draft) ([Colours]string, error) {
	var out [Colours]string
	t, _, err := d.Resolve()
	if err != nil {
		return out, err
	}
	for i := range out {
		if c := tt.ColourOf(t, i); c != nil {
			out[i] = strings.ToLower(c.Hex())
		}
	}
	return out, nil
}

func (w *Window) resolvedThemeID(dark bool) string {
	v := w.d.Settings.Get()
	id := v.LightTheme
	if dark {
		id = v.DarkTheme
	}
	if id == Tuios {
		id = w.tuiosTheme(dark)
	}
	return id
}

func (w *Window) canEditTheme(dark bool) bool {
	id := w.resolvedThemeID(dark)
	return id != "" && id != tt.OmarchyID
}

// EditTheme opens the theme editor on the theme of the dark or the light
// appearance.
func (w *Window) EditTheme(dark bool) {
	v := w.d.Settings.Peek()
	id := v.LightTheme
	if dark {
		id = v.DarkTheme
	}
	if id == Tuios {
		id = w.tuiosTheme(dark)
	}
	e := w.edit
	e.dark, e.draft, e.fresh = dark, nil, false
	e.notice.Set("")
	e.replace.Set(false)
	if id == "" || id == tt.OmarchyID {
		if w.d.Notify != nil {
			w.d.Notify(locales.ThemeEditNone())
		}
		return
	}
	var d *tt.Draft
	var err error
	if yours, _ := tt.ThemeFileOf(id); yours {
		d, err = tt.DraftOf(id)
	} else {
		d, err = tt.NewDraft(id)
		e.fresh = true
	}
	if err != nil {
		w.d.Notify(locales.ThemeEditFailed(err.Error()))
		return
	}
	now, err := draftColours(d)
	if err != nil {
		w.d.Notify(locales.ThemeEditFailed(err.Error()))
		return
	}
	base, err := draftColours(&tt.Draft{ID: d.ID, Base: d.Base})
	if err != nil {
		base = now
	}
	e.draft, e.base = d, base
	e.id.Set(d.ID)
	for i, h := range now {
		c, _ := parseHex(h)
		e.cols[i].Set(c)
		e.hex[i].Set(h)
	}
	e.open.Set(true)
}

func (w *Window) saveTheme() {
	e := w.edit
	d := e.draft
	if d == nil {
		e.open.Set(false)
		return
	}
	if e.fresh {
		d.ID = strings.TrimSpace(e.id.Peek())
	}
	for i := range Colours {
		c := e.cols[i].Peek()
		h := hexOf(c)
		if h == e.base[i] || c == (s.Color{}) {
			h = ""
		}
		d.Colours[i] = h
	}
	save := d.Save
	if e.replace.Peek() {
		save = d.SaveOver
	}
	if _, err := save(); err != nil {
		if errors.Is(err, tt.ErrChangedOnDisk) {
			e.replace.Set(true)
			e.notice.Set(locales.ThemeEditChangedOnDisk())
			return
		}
		e.notice.Set(locales.ThemeEditFailed(err.Error()))
		return
	}
	looks.Delete(d.ID)
	dark := e.dark
	w.update(func(v *settings.Settings) {
		if dark {
			v.DarkTheme = d.ID
		} else {
			v.LightTheme = d.ID
		}
	})
	w.d.Notify(locales.ThemeEditSaved(themeName(d.ID)))
	e.open.Set(false)
}

var (
	wellRow  = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center))
	editRows = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(36))
	editName = s.Of(s.FontSize(13), s.Width(110), s.NoShrink(true), s.TextColor(theme.Text2))
)

func slotName(i int) string {
	names := []func() string{locales.ColourBlack, locales.ColourRed, locales.ColourGreen, locales.ColourYellow,
		locales.ColourBlue, locales.ColourMagenta, locales.ColourCyan, locales.ColourWhite}
	if i < 8 {
		return names[i]()
	}
	return locales.ColourBright(strings.ToLower(names[i-8]()))
}

func (w *Window) colour(i int, label string, withHex bool) {
	e := w.edit
	ui.ColorWell(e.cols[i]).Label(label).Tooltip(label)
	ui.Watch(e.cols[i].Get, func(c, _ s.Color) {
		if c == (s.Color{}) {
			return
		}
		if h := hexOf(c); h != strings.ToLower(e.hex[i].Peek()) {
			if _, ok := parseHex(e.hex[i].Peek()); ok || e.hex[i].Peek() == "" {
				e.hex[i].Set(h)
			}
		}
	})
	if !withHex {
		return
	}
	in := field(e.hex[i], "#rrggbb", 96, true)
	in.OnChange(func() {
		if c, ok := parseHex(e.hex[i].Peek()); ok {
			e.cols[i].Set(c)
			e.notice.Set("")
		}
	})
	in.OnSubmit(func() {
		if _, ok := parseHex(e.hex[i].Peek()); !ok && e.hex[i].Peek() != "" {
			e.notice.Set(locales.ThemeEditBadHex(e.hex[i].Peek()))
			e.hex[i].Set(hexOf(e.cols[i].Peek()))
		}
	})
}

func (w *Window) editorView() {
	e := w.edit
	dialog.Show(e.open, dialog.Frame{
		Icon: dialog.IconGear, Title: locales.ThemeEditTitle(), Width: 620, Cancel: locales.ThemeEditCancel(),
		Primary: &dialog.Button{Label: locales.ThemeEditSave(), Keep: true, Run: w.saveTheme, Disabled: func() bool { return e.draft == nil }},
	}, func() {
		ui.Show(func() bool { return e.notice.Get() != "" }, func() { ui.Dynamic(func() { dialog.Warn(e.notice.Get()) }) })
		if e.draft == nil {
			return
		}
		detail := locales.ThemeEditBase(themeName(e.draft.Base))
		if e.fresh {
			detail += " " + locales.ThemeEditNameDetail()
		}
		dialog.Label(locales.ThemeEditName())
		ui.Row().Style(editRows).Children(func() {
			if e.fresh {
				field(e.id, e.draft.ID, 260, true)
			} else {
				ui.Text(themeName(e.draft.ID)).Style(s.FontSize(13.5))
			}
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(theme.Text3), s.Grow(1), s.MinWidth(0))
		})
		dialog.Label(locales.ThemeEditTerminal())
		dialog.Well(func() {
			for i, label := range []func() string{locales.ThemeEditText, locales.ThemeEditBackground, locales.ThemeEditSelection, locales.ThemeEditCursor} {
				ui.Row().Style(editRows).Children(func() {
					ui.Text(label()).Style(editName)
					w.colour(i, label(), true)
				})
			}
		})
		dialog.Label(locales.ThemeEditColours())
		dialog.Well(func() {
			for r, label := range []func() string{locales.ThemeEditNormal, locales.ThemeEditBright} {
				ui.Row().Style(editRows).Children(func() {
					ui.Text(label()).Style(editName)
					ui.Row().Style(wellRow).Children(func() {
						for n := range 8 {
							w.colour(4+r*8+n, slotName(r*8+n), false)
						}
					})
				})
			}
		})
	})
}
