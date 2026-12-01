package main

import (
	"encoding/json"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) openLauncher() {
	s := a.session(a.selected)
	if s == nil {
		a.toast(locales.LauncherNoSession())
		return
	}
	sid := s.ID
	a.verbOn(sid, "list-programs", nil, func(raw json.RawMessage, err error) {
		var res struct {
			Programs []struct {
				Name string `json:"name"`
				Path string `json:"path"`
			} `json:"programs"`
		}
		if err != nil || json.Unmarshal(raw, &res) != nil {
			a.toast(locales.LauncherFailed())
			return
		}
		if len(res.Programs) == 0 {
			a.toast(locales.LauncherEmpty())
			return
		}
		items := make([]paletteItem, 0, len(res.Programs))
		for _, p := range res.Programs {
			name, path := p.Name, p.Path
			items = append(items, paletteItem{title: name, detail: path, words: name + " " + path,
				run: func() { a.runProgram(sid, name, path) }})
		}
		a.openPalette()
		a.pal.custom, a.pal.customLabel = items, locales.LauncherLabel()
	})
}

func (a *App) runProgram(sid, name, path string) {
	a.verbOn(sid, "new-window", map[string]any{"name": name, "command": []string{path}}, func(_ json.RawMessage, err error) {
		if err != nil {
			a.toast(locales.LauncherRunFailed(name, err.Error()))
		}
	})
}
