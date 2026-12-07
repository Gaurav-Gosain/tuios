package main

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) chooseProject() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id, cur := s.ID, s.Project
	var items []paletteItem
	grouped := false
	for _, p := range a.projectsOf(a.hostOf(id)) {
		grouped = grouped || a.defaultProject(&p)
		pid := p.ID
		it := paletteItem{title: p.Name, run: func() { a.moveSession(id, pid) }}
		if pid == cur {
			it.detail = locales.SpaceInUse()
		}
		items = append(items, it)
	}
	if !grouped {
		items = append(items, paletteItem{title: locales.SpaceNone(), run: func() { a.moveSession(id, "sessions") }})
	}
	items = append(items, paletteItem{title: locales.SpaceNew(), run: func() { a.defer_(func() { a.newProjectFor(id) }) }})
	a.openPalette()
	a.pal.custom, a.pal.customLabel = items, locales.SpacePickLabel()
}

func (a *App) newProjectFor(id string) {
	a.openPrompt(&promptState{open: true, title: locales.SpaceNewTitle(), detail: locales.SpaceNewDetail(),
		placeholder: locales.SpaceNewPlaceholder(), action: locales.SpaceNewAction(),
		run: func(name string) {
			if name = strings.TrimSpace(name); name != "" {
				a.moveSession(id, name)
			}
		}})
}

func (a *App) renameProjectOf() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	if p := a.project(s.Project); p == nil || a.defaultProject(p) {
		a.toast(locales.SpaceRenameNone())
		return
	}
	a.startProjectRename(s.Project)
}

func (a *App) defaultProject(p *proto.Project) bool {
	id := p.ID
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	return id == "sessions"
}
