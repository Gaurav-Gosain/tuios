package phone

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

var chordKeys = func() map[ui.Key]string {
	m := map[ui.Key]string{
		ui.KeyTab: "tab", ui.KeyEnter: "enter", ui.KeyEscape: "esc", ui.KeySpace: "space",
		ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".", ui.KeySlash: "/",
		ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeySemicolon: ";", ui.KeyQuote: "'",
		ui.KeyLeft: "left", ui.KeyRight: "right", ui.KeyUp: "up", ui.KeyDown: "down",
	}
	for k := ui.KeyA; k <= ui.KeyZ; k++ {
		m[k] = string(rune('a' + int(k-ui.KeyA)))
	}
	for k := ui.Key0; k <= ui.Key9; k++ {
		m[k] = string(rune('0' + int(k-ui.Key0)))
	}
	return m
}()

func chordOf(ev ui.KeyEvent) string {
	if ev.Mods&(ui.Ctrl|ui.Alt) == 0 || ev.Mods&ui.Super != 0 {
		return ""
	}
	name, ok := chordKeys[ev.Key]
	if !ok {
		return ""
	}
	return appui.ChordOf(ev.Mods&ui.Ctrl != 0, ev.Mods&ui.Alt != 0, ev.Mods&ui.Shift != 0, name)
}

func (a *App) chordAction(ev ui.KeyEvent) string {
	k := chordOf(ev)
	if a.Settings().DisabledShortcuts[k] {
		return ""
	}
	id := appui.ChordAction(appui.DefaultChords, k)
	if id == actionAttention && a.terminalsOnly() {
		return ""
	}
	return id
}

func (a *App) chords(r func() Route) { a.listen(false, r) }

func (a *App) chordsAnywhere() { a.listen(true, func() Route { return Route{} }) }

func (a *App) listen(anywhere bool, r func() Route) {
	for id, keys := range appui.DefaultChords {
		if id == actionAttention && a.terminalsOnly() {
			continue
		}
		if anywhere != (id == actionInbox || id == actionSettings || id == actionAttention) {
			continue
		}
		for _, k := range keys {
			mods, key, ok := parseChord(k)
			if !ok {
				continue
			}
			ui.Shortcut(mods, key, func() {
				if !a.Settings().DisabledShortcuts[k] {
					a.runAction(r(), id)
				}
			})
		}
	}
}

func parseChord(chord string) (ui.Modifiers, ui.Key, bool) {
	parts := strings.Split(appui.NormalizeChord(chord), "+")
	var mods ui.Modifiers
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "ctrl":
			mods |= ui.Ctrl
		case "alt":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		}
	}
	name := parts[len(parts)-1]
	for k, n := range chordKeys {
		if n == name {
			return mods, k, true
		}
	}
	return 0, 0, false
}
