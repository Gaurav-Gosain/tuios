package main

import (
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var accentNames = []string{
	"red", "green", "yellow", "blue", "magenta", "cyan",
	"bright red", "bright green", "bright yellow", "bright blue", "bright magenta", "bright cyan",
}

var accentSlots = map[string]int{
	"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "purple": 5, "cyan": 6, "white": 7,
}

var accentLabels = map[string]func() string{
	"black": locales.ColourBlack, "red": locales.ColourRed, "green": locales.ColourGreen, "yellow": locales.ColourYellow,
	"blue": locales.ColourBlue, "magenta": locales.ColourMagenta, "purple": locales.ColourMagenta, "cyan": locales.ColourCyan,
	"white": locales.ColourWhite,
}

var accentDot = sync.OnceValue(func() *mygo.MenuIcon {
	svg, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><circle cx="8" cy="8" r="5" fill="#000"/></svg>`))
	if err != nil {
		return nil
	}
	icon, err := mygo.NewMenuIconSVG(svg, true)
	if err != nil {
		return nil
	}
	return icon
})

func accentKey(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_':
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(s)))
}

func accentSlot(s string) (int, bool) {
	key := accentKey(s)
	bright := strings.HasPrefix(key, "bright")
	if bright {
		key = key[len("bright"):]
	}
	slot, ok := accentSlots[key]
	if bright {
		slot += 8
	}
	return slot, ok
}

func accentLabel(s string) string {
	key := accentKey(s)
	if rest, ok := strings.CutPrefix(key, "bright"); ok {
		if l := accentLabels[rest]; l != nil {
			return locales.ColourBright(strings.ToLower(l()))
		}
	}
	if l := accentLabels[key]; l != nil {
		return l()
	}
	return strings.TrimSpace(s)
}

func sameAccent(a, b string) bool { return accentKey(a) == accentKey(b) }

func (a *App) accentColor(dark bool, s string) (ui.Color, bool) {
	if strings.TrimSpace(s) == "" {
		return ui.Color{}, false
	}
	if slot, ok := accentSlot(s); ok {
		light, darkTerm := a.termThemes()
		t := light
		if dark {
			t = darkTerm
		}
		if t == nil {
			return ui.Color{}, false
		}
		return t.Palette[slot], true
	}
	if h := strings.ToLower(strings.TrimSpace(s)); validHex(h) {
		return ui.Hex(h), true
	}
	return ui.Color{}, false
}

func (a *App) paneAccent(s *proto.Session, paneID string) string {
	if v := a.prefs.PaneAccents[paneID]; v != "" {
		return v
	}
	if s != nil {
		return s.Accent
	}
	return ""
}

func (a *App) setSessionAccent(id, accent string) {
	s := a.session(id)
	if s == nil {
		return
	}
	s.Accent = accent
	a.call(id, "verb", proto.VerbParams{Verb: "set-session-accent", Session: id, Args: map[string]any{"accent": accent}}, func(err error) {
		if err != nil {
			a.toast(locales.AccentFailed(err.Error()))
		}
	})
}

func (a *App) setPaneAccent(id, accent string) {
	if id == "" {
		return
	}
	if a.prefs.PaneAccents == nil {
		a.prefs.PaneAccents = map[string]string{}
	}
	if accent == "" {
		delete(a.prefs.PaneAccents, id)
	} else {
		a.prefs.PaneAccents[id] = accent
	}
	for pid := range a.prefs.PaneAccents {
		if !a.paneKnown(pid) {
			delete(a.prefs.PaneAccents, pid)
		}
	}
	a.savePrefs()
}

func (a *App) paneKnown(id string) bool {
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		for _, list := range [][]proto.Pane{s.Panes, s.Others, s.Minimized, s.Scratch} {
			for j := range list {
				if list[j].ID == id {
					return true
				}
			}
		}
	}
	return false
}

func (a *App) accentMenu(m *ui.Menu, dark bool, cur string, set func(string)) {
	a.accentMenuAs(m, locales.AccentMenu(), dark, cur, set)
}

func (a *App) accentMenuAs(m *ui.Menu, label string, dark bool, cur string, set func(string)) {
	m.Submenu(label, func(m *ui.Menu) {
		if m.Item(locales.AccentNone()).Checked(cur == "").Chosen() {
			a.defer_(func() { set("") })
		}
		m.Separator()
		for _, name := range accentNames {
			it := m.Item(accentLabel(name)).Checked(cur != "" && sameAccent(cur, name))
			if dot := accentDot(); dot != nil {
				it.Icon(dot)
				if col, ok := a.accentColor(dark, name); ok {
					it.IconColor(col)
				}
			}
			if it.Chosen() {
				a.defer_(func() { set(name) })
			}
		}
	})
}

func (a *App) chooseAccent(label, cur string, set func(string)) {
	none := paletteItem{title: locales.AccentNone(), run: func() { set("") }}
	if cur == "" {
		none.detail = locales.AccentInUse()
	}
	items := []paletteItem{none}
	for _, name := range accentNames {
		it := paletteItem{title: accentLabel(name), words: name, run: func() { set(name) }}
		if col, ok := a.accentColor(a.seenDark, name); ok {
			it.swatch = &col
		}
		if cur != "" && sameAccent(cur, name) {
			it.detail = locales.AccentInUse()
		}
		items = append(items, it)
	}
	a.openPalette()
	a.pal.custom, a.pal.customLabel = items, label
}

func (a *App) chooseSessionAccent() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := s.ID
	a.chooseAccent(locales.AccentSessionLabel(), s.Accent, func(v string) { a.setSessionAccent(id, v) })
}

func (a *App) choosePaneAccent() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := a.focusOf(s)
	if id == "" {
		return
	}
	a.chooseAccent(locales.AccentPaneLabel(), a.prefs.PaneAccents[id], func(v string) { a.setPaneAccent(id, v) })
}

func accentBar(c *ui.Context, key string, col ui.Color, inset float32) {
	ui.Box(c.Key(key)).Absolute().Left(2).Top(inset).Bottom(inset).Width(3).Radius(1.5).Background(col).PassThrough()
}
