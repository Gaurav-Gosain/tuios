package main

import (
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	popupMargin = 24
	popupPad    = 12
)

func shownPopup(s *proto.Session) *proto.Pane {
	if s == nil || len(s.Popups) == 0 {
		return nil
	}
	return &s.Popups[len(s.Popups)-1]
}

func popupExtent(spec, fallback string, room, cell, chrome float32) float32 {
	v, pct, err := session.ParsePopupSize(spec)
	if err != nil {
		v, pct, err = session.ParsePopupSize(fallback)
	}
	size := room
	switch {
	case err != nil:
	case pct:
		size = room * float32(v) / 100
	default:
		size = float32(v)*cell + chrome
	}
	return max(min(size, room-2*popupMargin), min(160, room))
}

func (a *App) popupView(c *ui.Context, pal *palette, stack ui.Element) {
	s := a.workSession()
	p := shownPopup(s)
	if p == nil {
		if a.popShown != "" {
			a.popShown = ""
			if s != nil {
				a.wantFocus = a.focusOf(s)
			}
		}
		return
	}
	b := stack.Bounds()
	if b.W <= 0 || b.H <= 0 {
		return
	}
	cw, ch := a.cell.w, a.cell.h
	if cw <= 0 || ch <= 0 {
		cw, ch = 8, 17
	}
	w := popupExtent(p.PopupWidth, session.PopupDefaultWidth, b.W, cw, 2*popupPad)
	h := popupExtent(p.PopupHeight, session.PopupDefaultHeight, b.H, ch, headerH+popupPad)
	title := p.Title
	if title == "" {
		title = locales.PopupTitle()
	}
	ui.Box(c.Key("popup-veil")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(pal.veil)
	bg := lookFor(c).term.Background
	if p.Surface != "" {
		bg = pal.card
	}
	panel := floating(ui.Column(c.Key("popup-"+p.ID)).Absolute().Left((b.W-w)/2).Top((b.H-h)/2).Width(w).Height(h).
		Radius(rPane).Clip().Background(bg).AlignItems(ui.Stretch).Label(title), pal)
	if k := panel.Keyframes("in", enterKeys); k < 1 {
		panel.Cache().Opacity(k).Translate(0, -4*(1-k))
	}
	if p.Surface != "" {
		ref := a.paneRef("popup-panel")
		panel.Focusable().FocusRing(false).Bind(ref)
		a.focusPopup(c, p.ID, ref)
		if panel.Shortcut(0, ui.KeyEscape) {
			a.closePopup()
		}
	}
	panel.Children(func() {
		ui.Row(c.Key("popup-head")).Height(headerH).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(0, 8, 0, 16).Children(func() {
			ui.Text(c, title).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			if p.Dir != "" {
				ui.Text(c, proto.ShortDir(p.Dir)).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0).Shrink(2)
			}
			ui.Spacer(c)
			if keys := glyphs(a.actionKeys("popup.close")); keys != "" {
				keyHint(c, pal, keys, locales.PopupCloseHint())
			}
			iconButton(c, "popup-close", closeIcon, a.tip(locales.ActionClosePopup(), "popup.close"), pal, a.closePopup)
		})
		body := ui.Column(c.Key("popup-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
		if p.Surface == "" {
			body.Padding(0, popupPad/2, popupPad/2, popupPad/2)
		}
		body.Children(func() { a.popupBody(c, pal, s, p) })
	})
}

func (a *App) popupBody(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane) {
	if p.Surface != "" {
		a.drawTML(c, pal, a.tmlFor(p.Surface), "popup")
		return
	}
	a.ensureTerm(p.ID)
	e := a.terms[p.ID]
	switch {
	case e != nil && e.term != nil:
		ref := a.paneRef(p.ID)
		terminal.View(c.Key("term-"+p.ID), e.term).Fill().Bind(ref)
		a.focusPopup(c, p.ID, ref)
	case e != nil && e.err != "":
		a.message(c, pal, locales.PaneCantShow(), e.err, "", nil)
	default:
		ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c) })
	}
}

func (a *App) closePopup() {
	s := a.workSession()
	p := shownPopup(s)
	if p == nil {
		a.toast(locales.PopupNone())
		return
	}
	a.verbOn(s.ID, "close-window", map[string]any{"window": p.ID}, nil)
}

func (a *App) focusPopup(c *ui.Context, id string, ref *ui.Handle) {
	if a.popShown == id {
		return
	}
	if ref.Focused(c) {
		a.popShown = id
		return
	}
	ref.Focus()
	if a.win != nil {
		a.win.Invalidate()
	}
}
