package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type pipState struct {
	pane string
	sid  string
}

const (
	pipW, pipH   = 420, 240
	pipMargin    = 14
	pipRefresh   = time.Second
	pipShotFont  = 10
	pipHeaderTop = 30
)

func (a *App) togglePiP() {
	if a.pip.pane != "" {
		_, p, _ := a.paneAnywhere(a.pip.pane)
		name := ""
		if p != nil {
			name = p.PaneName()
		}
		a.pip = pipState{}
		a.toast(locales.PipUnpinned(name))
		return
	}
	s := a.session(a.selected)
	if s == nil || a.focusOf(s) == "" {
		a.toast(locales.PipNoFocus())
		return
	}
	p := s.PaneByID(a.focusOf(s))
	if p == nil || p.Browser() {
		a.toast(locales.PipNoFocus())
		return
	}
	a.pip = pipState{pane: p.ID, sid: s.ID}
	a.toast(locales.PipPinned(p.PaneName()))
}

func (a *App) paneAnywhere(id string) (s *proto.Session, p *proto.Pane, onStage bool) {
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if p := s.PaneByID(id); p != nil {
			return s, p, s.ID == a.selected && (s.Zoomed == "" || s.Zoomed == id)
		}
		for _, list := range [][]proto.Pane{s.Others, s.Minimized} {
			for j := range list {
				if list[j].ID == id {
					return s, &list[j], false
				}
			}
		}
	}
	return nil, nil, false
}

func (a *App) pipView(c *ui.Context, pal *palette) {
	if a.pip.pane == "" || !a.loaded {
		return
	}
	s, p, onStage := a.paneAnywhere(a.pip.pane)
	if p == nil {
		a.pip = pipState{}
		a.toast(locales.PipClosed())
		return
	}
	if onStage || a.ck.open {
		return
	}
	sh := a.shot(s.ID, p.ID, pipRefresh)
	c.After(pipRefresh)
	ww, wh := c.Size()
	w, h := min(float32(pipW), ww*0.4), min(float32(pipH), wh*0.4)
	sid, pid := s.ID, p.ID
	box := floating(ui.Column(c.Key("pip")).Absolute().Right(pipMargin).Bottom(pipMargin).Width(w).Height(h).
		Radius(rPane).Background(pal.popover).Clip(), pal).Label(locales.PipLabel(p.PaneName()))
	box.Tooltip(locales.PipTip())
	if box.Clicked() {
		a.defer_(func() { a.jumpToPane(sid, pid) })
	}
	box.Children(func() {
		ui.Row(c.Key("pip-head")).Height(pipHeaderTop).Shrink(0).Padding(0, 6, 0, 10).Gap(sp2).AlignItems(ui.Center).Children(func() {
			statusIcon(c, pal, p.Status, false, 12)
			oneLine(c, p.PaneName(), fsSmall, wSemibold).TextColor(pal.text).Shrink(1).MinWidth(0)
			oneLine(c, a.railName(s), fsSmall, 0).TextColor(pal.textFaint).Shrink(2).MinWidth(0)
			ui.Spacer(c)
			iconButton(c, "pip-close", closeIcon, locales.PipUnpin(), pal, func() { a.pip = pipState{} })
		})
		ui.Box(c).Height(1).Shrink(0).Background(pal.divider)
		a.shotView(c, pal, sh, pipShotFont)
	})
}
