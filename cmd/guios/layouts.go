package main

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) saveLayout() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	sid := s.ID
	a.openPrompt(&promptState{open: true, title: locales.PromptSaveLayout(), detail: locales.PromptSaveLayoutDetail(),
		placeholder: locales.PromptSaveLayoutPlaceholder(),
		run: func(name string) {
			name = strings.TrimSpace(name)
			if name == "" {
				return
			}
			a.call(sid, "layout.save", proto.LayoutTemplateParams{Session: sid, Name: name}, func(err error) {
				if err != nil {
					a.toast(err.Error())
					return
				}
				a.toast(locales.ToastLayoutSaved(name))
			})
		}})
}

func (a *App) openLayouts() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	sid := s.ID
	h := a.hostOf(sid)
	if h.cl == nil {
		a.toast(locales.HostNotConnected(h.label()))
		return
	}
	cl := h.cl
	go func() {
		var ls []proto.SavedLayout
		err := cl.Call("layout.list", proto.LayoutTemplateParams{Session: sid}, &ls)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			if len(ls) == 0 {
				a.toast(locales.LayoutsNone())
				return
			}
			a.openPalette()
			a.pal.custom, a.pal.customLabel = a.layoutItems(sid, ls), locales.LayoutsLabel()
		})
	}()
}

func (a *App) layoutItems(sid string, ls []proto.SavedLayout) []paletteItem {
	now := time.Now()
	items := make([]paletteItem, 0, len(ls))
	for _, l := range ls {
		name := l.Name
		detail := locales.LayoutPanes(l.Panes)
		if l.SavedAt > 0 {
			detail += " · " + ago(l.SavedAt, now)
		}
		items = append(items, paletteItem{title: name, detail: detail, words: "layout",
			run: func() { a.loadLayout(sid, name) },
			menu: func(m *ui.Menu) {
				if m.Item(locales.LayoutLoad()).Chosen() {
					a.pal.open = false
					a.loadLayout(sid, name)
				}
				m.Separator()
				if m.Item(locales.LayoutDelete()).Chosen() {
					a.deleteLayout(sid, name)
				}
			}})
	}
	return items
}

func (a *App) loadLayout(sid, name string) {
	a.call(sid, "layout.load", proto.LayoutTemplateParams{Session: sid, Name: name}, func(err error) {
		if err != nil {
			a.toast(err.Error())
			return
		}
		a.toast(locales.ToastLayoutLoaded(name))
	})
}

func (a *App) deleteLayout(sid, name string) {
	a.confirm = &confirmation{open: true, title: locales.ConfirmDeleteLayout(name), detail: locales.ConfirmDeleteLayoutDetail(),
		action: locales.LayoutDelete(), destroy: true,
		run: func() {
			a.call(sid, "layout.delete", proto.LayoutTemplateParams{Session: sid, Name: name}, func(err error) {
				if err != nil {
					a.toast(err.Error())
					return
				}
				a.toast(locales.ToastLayoutDeleted(name))
				if a.pal.open && a.pal.customLabel == locales.LayoutsLabel() {
					a.openLayouts()
				}
			})
		}}
}
