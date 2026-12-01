package main

import (
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type findState struct {
	pane    string
	query   string
	focus   bool
	focused bool
	input   ui.Handle
}

func (a *App) openFind() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := a.focusOf(s)
	if id == "" {
		return
	}
	if a.find.pane != id {
		if t := a.findTerm(); t != nil {
			t.EndSearch()
		}
	}
	a.find.pane, a.find.focus = id, true
}

func (a *App) findStep(back bool) {
	if a.find.pane == "" {
		a.openFind()
		return
	}
	if e := a.webs[a.find.pane]; e != nil {
		a.findInPage(e, true, back)
		return
	}
	t := a.findTerm()
	if t == nil {
		return
	}
	if back {
		t.SearchPrevious()
	} else {
		t.SearchNext()
	}
}

func (a *App) closeFind() {
	if t := a.findTerm(); t != nil {
		t.EndSearch()
	}
	pane := a.find.pane
	if e := a.webs[pane]; e != nil && e.view != nil {
		e.findText, e.found = "", mygo.FindResult{}
		e.findSeq++
		go e.view.Page().StopFindInPage()
	}
	a.find.pane = ""
	if pane != "" {
		a.paneRef(pane).Focus()
	}
}

func (a *App) findTerm() *terminal.Terminal {
	if e := a.terms[a.find.pane]; e != nil {
		return e.term
	}
	return nil
}

const findBarW = 12 + 4 + 14 + 180 + 56 + 4 + 3*hControl + 5*4

const findFieldMin = 56

func (a *App) findBar(c *ui.Context, pal *palette, p *proto.Pane, t *terminal.Terminal) {
	f := &a.find
	if f.query != "" && t.SearchStatus().Text != f.query {
		t.Search(f.query)
	}
	bar := ui.Row(c.Key("find")).Absolute().Top(8).Right(12).Height(36).Padding(0, 4, 0, 12).Gap(4).
		AlignItems(ui.Center).Radius(rCard).Background(pal.popover).Label(locales.FindLabel())
	narrow, arrows, icon := false, true, true
	if w := a.paneRef(p.ID).Bounds(c).W; w > 0 && w-24 < findBarW {
		narrow = true
		bar.Left(12)
		room := w - 24
		arrows = room >= findBarW-180-56+findFieldMin
		icon = room >= 12+4+14+findFieldMin+4+hControl+3*4
	}
	floating(bar, pal).Children(func() {
		if icon {
			ui.Icon(c, searchIcon).Size(14, 14).TextColor(pal.textMuted).Shrink(0)
		}
		in := ui.TextInputBase(c.Key("q"), &f.query).FontSize(fsBody).Placeholder(locales.FindPlaceholder()).Bind(&f.input)
		if narrow {
			in.Basis(180).Shrink(1).MinWidth(findFieldMin)
		} else {
			in.Width(180)
		}
		if f.focus {
			f.focus, f.focused = false, true
			in.Focus().SetTextSelection(0, utf8.RuneCountInString(f.query))
		}
		if in.Changed() {
			t.Search(f.query)
		}
		switch {
		case in.Submitted() && c.Modifiers()&ui.Shift != 0:
			t.SearchPrevious()
		case in.Submitted():
			t.SearchNext()
		}
		st := t.SearchStatus()
		count := ""
		switch {
		case f.query == "":
		case st.Total == 0 && !st.Searching:
			count = locales.FindNoMatches()
		case st.Total > 0:
			count = locales.FindCount(itoa(st.Selected), itoa(st.Total))
		}
		ct := ui.Text(c, count).FontSize(fsSmall).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine().MinWidth(56).TextAlign(ui.End).Margin(0, 4, 0, 0)
		if narrow {
			ct.Ellipsis("…").MinWidth(0).Shrink(1)
		}
		if arrows {
			iconButton(c, "next", chevronUpIcon, a.tip(locales.ActionFindNext(), "find.next"), pal, t.SearchNext)
			iconButton(c, "previous", chevronDownIcon, a.tip(locales.ActionFindPrevious(), "find.previous"), pal, t.SearchPrevious)
		}
		iconButton(c, "close", closeIcon, locales.FindClose(), pal, func() { a.defer_(a.closeFind) })
	})
	if bar.Shortcut(0, ui.KeyEscape) {
		a.defer_(a.closeFind)
	}
}
