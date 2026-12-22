package main

import (
	"runtime"

	"github.com/Gaurav-Gosain/mygo/transfer"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type multifocus map[string]bool

func (a *App) toggleMultifocus() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := a.focusOf(s)
	if id == "" {
		return
	}
	a.toggleMultifocusPane(s, id)
}

func (a *App) toggleMultifocusPane(s *proto.Session, id string) {
	if a.mf[id] {
		delete(a.mf, id)
		a.toast(locales.MultifocusRemoved())
		return
	}
	if p := paneByID(s, id); p == nil || p.Browser() || p.Surface != "" {
		a.toast(locales.MultifocusTerminalsOnly())
		return
	}
	if a.mf == nil {
		a.mf = multifocus{}
	}
	a.mf[id] = true
	a.toast(locales.MultifocusCount(a.multifocusShown(s)))
}

func (a *App) toggleMultifocusAll() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	var ids []string
	allIn := true
	for i := range s.Panes {
		p := &s.Panes[i]
		if p.Browser() || p.Surface != "" {
			continue
		}
		ids = append(ids, p.ID)
		allIn = allIn && a.mf[p.ID]
	}
	if len(ids) == 0 {
		return
	}
	if allIn {
		for _, id := range ids {
			delete(a.mf, id)
		}
		a.toast(locales.MultifocusCleared())
		return
	}
	if a.mf == nil {
		a.mf = multifocus{}
	}
	for _, id := range ids {
		a.mf[id] = true
	}
	a.toast(locales.MultifocusCount(a.multifocusShown(s)))
}

func (a *App) clearMultifocus() {
	a.mf = nil
	a.toast(locales.MultifocusCleared())
}

func (a *App) multifocusShown(s *proto.Session) int {
	n := 0
	for i := range s.Panes {
		if a.mf[s.Panes[i].ID] {
			n++
		}
	}
	return n
}

func (a *App) multifocusPeers(id string) []string {
	if len(a.mf) < 2 || !a.mf[id] {
		return nil
	}
	s := a.session(a.selected)
	if s == nil || a.focusOf(s) != id {
		return nil
	}
	v := a.viewOf(s)
	var out []string
	for i := range s.Panes {
		if p := s.Panes[i].ID; p != id && a.mf[p] && (v == nil || !a.viewerCovers(v, p)) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) mirrorKey(id string, mods ui.Modifiers, key ui.Key) {
	peers := a.multifocusPeers(id)
	if len(peers) == 0 || typesText(mods, key) {
		return
	}
	b := keyInput(mods, key)
	if len(b) == 0 {
		return
	}
	for _, p := range peers {
		if t := a.termFor(p); t != nil {
			t.Send(b)
		}
	}
}

func (a *App) mirrorText(id, text string) {
	if text == "" {
		return
	}
	for _, p := range a.multifocusPeers(id) {
		if t := a.termFor(p); t != nil {
			t.Send([]byte(text))
		}
	}
}

func (a *App) mirrorPaste(id string, d transfer.Data) {
	peers := a.multifocusPeers(id)
	if len(peers) == 0 {
		return
	}
	text, _ := d.Read(transfer.Text)
	if len(text) == 0 {
		return
	}
	for _, p := range peers {
		if t := a.termFor(p); t != nil {
			t.Paste(string(text))
		}
	}
}

func (a *App) multifocusChip(c *ui.Context, pal *palette, p *proto.Pane) {
	if !a.mf[p.ID] {
		return
	}
	chip(c, pal, pal.accent.Alpha(0.14), pal.accentText, func() {
		oneLine(c, locales.MultifocusChip(), fsSmall, wMedium)
	}).Shrink(0).Tooltip(locales.MultifocusChipTip(multifocusClick()))
}

func multifocusClick() string {
	if runtime.GOOS == "darwin" {
		return "⇧⌘-click"
	}
	return "Ctrl+Shift+click"
}

func paneByID(s *proto.Session, id string) *proto.Pane {
	if s == nil {
		return nil
	}
	for i := range s.Panes {
		if s.Panes[i].ID == id {
			return &s.Panes[i]
		}
	}
	return nil
}
