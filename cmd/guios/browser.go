package main

import (
	"cmp"
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type webEntry struct {
	view         *mygo.WebView
	err          string
	url, title   string
	told         [2]string
	loading      bool
	back, fwd    bool
	address      string
	editing      bool
	focusAddress bool
	focused      bool
	found        mygo.FindResult
	findSeq      int
	findText     string
	iconURL      string
}

func browserUA() string {
	if runtime.GOOS == "darwin" {
		return "Version/18.0 Safari/605.1.15"
	}
	return ""
}

func (a *App) ensureWeb(p *proto.Pane) *webEntry {
	if e := a.webs[p.ID]; e != nil {
		return e
	}
	e := &webEntry{url: p.URL, title: p.Title, address: p.URL, told: [2]string{p.URL, p.Title}}
	if p.URL == proto.BlankURL {
		e.address, e.focusAddress = "", true
	}
	a.webs[p.ID] = e
	if a.win == nil {
		return e
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{DevTools: mygo.DevToolsEnabled, UserAgentSuffix: browserUA(), ContentRules: a.adRules()},
	})
	if err != nil {
		e.err = err.Error()
		return e
	}
	e.view = v
	id := p.ID
	page := v.Page()
	page.OnDidNavigate(func(url string) {
		a.update(func() {
			if a.webs[id] != e {
				return
			}
			if url != e.url {
				e.title = ""
			}
			e.url, e.err, e.iconURL = url, "", ""
			if !e.editing {
				e.address = url
			}
			e.syncNav()
			a.tellPage(id, e)
		})
	})
	page.OnPageTitleUpdated(func(t *mygo.TitleEvent) {
		a.update(func() {
			if a.webs[id] != e {
				return
			}
			e.title = t.Title
			if url := page.URL(); url != "" {
				e.url = url
				if !e.editing {
					e.address = url
				}
			}
			e.syncNav()
			a.tellPage(id, e)
			a.findFavicon(e)
		})
	})
	page.OnDidFinishLoad(func() {
		a.update(func() {
			e.syncNav()
			a.findFavicon(e)
		})
	})
	page.OnDidFailLoad(func(err *mygo.LoadError) {
		a.update(func() {
			e.syncNav()
			if err.Code != -999 && err.Description != "" {
				e.err = err.Description
			}
		})
	})
	page.OnRenderProcessGone(func(string) { page.Reload() })
	if p.URL != proto.BlankURL {
		e.load(p.URL)
	}
	return e
}

func (e *webEntry) syncNav() {
	if e.view == nil || e.view.IsDestroyed() {
		return
	}
	page := e.view.Page()
	e.back, e.fwd, e.loading = page.CanGoBack(), page.CanGoForward(), page.IsLoading()
}

func (e *webEntry) load(text string) {
	url := proto.BrowserURL(text)
	if e.url != url {
		e.title = ""
	}
	e.url, e.address, e.err = url, url, ""
	if e.view == nil {
		return
	}
	if err := e.view.Page().LoadURL(url); err != nil {
		e.err = err.Error()
	}
	e.loading = true
}

func (a *App) tellPage(id string, e *webEntry) {
	if e.url == "" || e.told == [2]string{e.url, e.title} {
		return
	}
	e.told = [2]string{e.url, e.title}
	if s := a.sessionOfPane(id); s != nil {
		if p := s.PaneByID(id); p != nil {
			p.URL = e.url
			if !p.Named {
				p.Title = e.title
			}
		}
	}
	a.call(id, "pane.page", proto.PageParams{ID: id, URL: e.url, Title: e.title}, nil)
}

func (a *App) dropWeb(id string) {
	if e := a.webs[id]; e != nil {
		if e.view != nil {
			e.view.Destroy()
		}
		delete(a.webs, id)
	}
}

func (a *App) sessionOfPane(id string) *proto.Session {
	for i := range a.st.Sessions {
		if a.st.Sessions[i].PaneByID(id) != nil {
			return &a.st.Sessions[i]
		}
	}
	return nil
}

func (a *App) isBrowser(id string) bool {
	if s := a.sessionOfPane(id); s != nil {
		return s.PaneByID(id).Browser()
	}
	return false
}

func (a *App) openBrowser(url string) {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	sid := s.ID
	a.closeViewThen(s, func() {
		s := a.session(sid)
		if s == nil || a.selected != sid {
			return
		}
		if a.ck.open {
			a.closeCockpit()
		}
		if a.side.coverWidth > 0 {
			a.leftForced, a.side.forced = false, false
		}
		at := a.focusOf(s)
		if e := a.webs[at]; e != nil && url == "" {
			e.focusAddress = true
			return
		}
		if url == "" {
			url = proto.BlankURL
		}
		a.split(s, proto.CreateParams{Split: at, Direction: "right", URL: url})
	})
}

func (a *App) focusAddress() {
	if s := a.session(a.selected); s != nil && a.webs[a.focusOf(s)] != nil {
		a.openBrowser("")
	}
}

func (a *App) paneBrowser(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, p *proto.Pane, top, left, right, multi, focused, hovered bool) (dragging bool) {
	e := a.ensureWeb(p)
	ref := a.paneRef(p.ID)
	blank := e.url == proto.BlankURL
	var tools ui.Element
	tools, dragging = a.browserBar(c, pal, bar, shown, s, p, e, top, left, right, multi, focused, hovered)
	if blank && e.url != proto.BlankURL {
		c.Invalidate()
	}
	ui.Box(c.Key("body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		switch {
		case blank:
			ui.Column(c).Fill().Center().Gap(10).Children(func() {
				ui.Icon(c, globeIcon).Size(36, 36).TextColor(pal.textFaint)
				ui.Text(c, locales.BrowserBlank()).FontSize(fsBody).TextColor(pal.textMuted)
			})
		case e.view == nil:
			a.message(c, pal, locales.BrowserCantShow(), e.err, "", nil)
		default:
			web := ui.WebView(c.Key("web"), e.view).Grow(1).Bind(ref)
			if web.Hovered() && tools.PressedOutside() && a.focusOf(s) != p.ID {
				a.setFocus(s, p.ID)
			}
			switch {
			case ref.Focused(c) && !e.focused:
				e.focused = true
				e.view.Focus()
				if a.focusOf(s) != p.ID {
					a.setFocus(s, p.ID)
				}
			case !ref.Focused(c):
				e.focused = false
			}
			if e.err != "" {
				a.browserError(c, pal, e)
			}
			if a.find.pane == p.ID {
				a.browserFind(c, pal, e)
			}
		}
	})
	return dragging
}

func (a *App) browserBar(c *ui.Context, pal *palette, bar ui.TitleBar, shown float32, s *proto.Session, p *proto.Pane, e *webEntry, top, left, right, multi, focused, hovered bool) (ui.Element, bool) {
	pad := float32(16)
	strip, compact := float32(0), false
	if top && left {
		strip, compact = a.stripRoom(c, s, p.ID)
		pad = a.chrome.headerPad + strip
	}
	w, ok := a.motion.width[p.ID]
	if !ok {
		w = a.paneRef("card-" + p.ID).Bounds(c).W
	}
	buttons := float32(2 * hControl)
	if multi {
		buttons *= 2
	}
	need := pad + 10 + 3*hControl + 2*8 + 7*2 + buttons + a.cornerW(top && right)
	address := max(120, natural(c, locales.BrowserAddress(), fsBody, 0)+48)
	extra := float32(0)
	if w > 0 && w < need+address {
		extra = 34
	}
	stackControls := w > 0 && w < need
	if stackControls {
		extra += 32
	}
	h := ui.Row(c.Key("hdr")).Height(headerH+extra).Shrink(0).AlignItems(ui.Center).Padding(0, 10, extra, pad-6).Gap(2)
	if h.Pressed() && !focused {
		a.setFocus(s, p.ID)
		a.paneRef(p.ID).Focus()
	}
	dragging := false
	h.Children(func() {
		if top && left {
			a.sidebarButtons(c, pal, bar, shown, s, strip > 0, compact)
		}
		navButton(c, "back", chevronLeftIcon, locales.BrowserBack(), e.back, pal, func() { e.view.Page().GoBack() })
		navButton(c, "forward", chevronIcon, locales.BrowserForward(), e.fwd, pal, func() { e.view.Page().GoForward() })
		if e.loading {
			navButton(c, "stop", closeIcon, locales.BrowserStop(), true, pal, func() { e.view.Page().Stop(); e.loading = false })
			c.After(500 * time.Millisecond)
			e.syncNav()
		} else {
			navButton(c, "reload", reloadIcon, locales.BrowserReload(), e.view != nil && e.url != proto.BlankURL, pal, func() {
				e.view.Page().Reload()
				e.loading = true
			})
		}
		gap := ui.Box(c.Key("drag-l")).Width(8).Shrink(0).AlignSelf(ui.Stretch)
		dragging = a.addressBar(c, pal, s, p, e, multi, extra > 0)
		rest := ui.Box(c.Key("drag")).Grow(1).MinWidth(8).AlignSelf(ui.Stretch)
		if top {
			gap.DragWindow()
			rest.DragWindow()
		}
		controls := ui.Row(c.Key("buttons")).AlignItems(ui.Center)
		if stackControls {
			controls.Absolute().Left(8).Right(8).Bottom(40).Height(32).Justify(ui.Center)
		}
		controls.Children(func() {
			a.paneControls(c, pal, s, p, hovered && !dragging, multi)
		})

		if top && right {
			a.showRightButton(c, pal)
			a.controlsRoom(c, 2)
		}
	})
	return h, dragging
}

func navButton(c *ui.Context, key string, svg *ui.SVG, label string, enabled bool, pal *palette, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Size(28, 26).Radius(rRow).Center().TextColor(pal.textMuted).Label(label).Tooltip(label).Disabled(!enabled)
	switch {
	case !enabled:
		b.TextColor(pal.textFaint.Alpha(0.6))
	case b.Pressed():
		b.Background(pal.rowHover.Alpha(0.12))
	case b.Hovered():
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() { ui.Icon(c, svg).Size(16, 16) })
	if enabled && b.Clicked() {
		fn()
	}
}

func (a *App) addressBar(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, e *webEntry, multi, below bool) (dragging bool) {
	blank := e.url == proto.BlankURL
	frame := ui.Row(c.Key("address")).Grow(100).MinWidth(120).MaxWidth(760).Height(28).Padding(0, 10, 0, 4).Gap(3).Radius(rControl).
		AlignItems(ui.Center).Background(pal.chip).Cursor(ui.CursorText)
	if below {
		frame.Absolute().Left(10).Right(10).Bottom(6).MinWidth(0)
	}
	var in ui.Element
	frame.Children(func() {
		grip := ui.Row(c.Key("grip")).Size(22, 22).Radius(rRow).Center().Shrink(0).TextColor(pal.textFaint)
		if multi {
			grip.Drag(paneDrag{s.ID, p.ID}).Tooltip(locales.PaneDragTip())
			dragging = grip.Dragging()
			switch {
			case dragging:
				floating(grip.Background(pal.popover), pal)
			case grip.Hovered():
				grip.Background(pal.rowHover).TextColor(pal.textMuted).Cursor(ui.CursorGrab)
			}
		}
		grip.Children(func() {
			if icon := a.favicon(e); icon != nil && !blank {
				ui.Image(c, icon).Size(14, 14).Radius(rChip)
			} else {
				ui.Icon(c, globeIcon).Size(14, 14)
			}
		})
		hint := locales.BrowserAddress()
		if w := frame.Bounds().W; w > 0 && w < natural(c, hint, fsBody, 0)+48 {
			hint = locales.CommonSearch()
			frame.Tooltip(cmp.Or(e.address, locales.BrowserAddress()))
		}
		in = ui.TextInputBase(c.Key("in"), &e.address).Grow(1).MinWidth(0).FontSize(fsBody).
			Placeholder(hint).Label(locales.BrowserAddress())
		if blank {
			in.Bind(a.paneRef(p.ID))
		}
	})
	focused := in.Focused()
	e.editing = focused
	glow := frame.Animate("glow", b2f(focused), dFade)
	if glow > 0 {
		frame.InsetShadow(0, 0, 0, 1.5, pal.accent.Alpha(glow))
	}
	if frame.Pressed() && !focused {
		in.Focus()
	}
	if e.focusAddress {
		e.focusAddress = false
		in.Focus().SetTextSelection(0, utf8.RuneCountInString(e.address))
		if a.focusOf(s) != p.ID {
			a.setFocus(s, p.ID)
		}
	}
	if focused && a.focusOf(s) != p.ID {
		a.setFocus(s, p.ID)
	}
	if in.Submitted() && e.address != "" {
		e.load(e.address)
		e.focused = false
		a.paneRef(p.ID).Focus()
		a.tellPage(p.ID, e)
	}
	if frame.Shortcut(0, ui.KeyEscape) {
		e.address = e.url
		if e.url == proto.BlankURL {
			e.address = ""
		}
	}
	if !focused && e.url != proto.BlankURL {
		e.address = e.url
	}
	return dragging
}

func (a *App) browserError(c *ui.Context, pal *palette, e *webEntry) {
	bar := ui.Row(c.Key("error")).Absolute().Top(8).Left(12).Right(12).Padding(8, 8, 8, 12).Gap(8).
		AlignItems(ui.Center).Radius(rCard).Background(pal.popover)
	floating(bar, pal).Children(func() {
		ui.Text(c, e.err).FontSize(fsSmall).TextColor(pal.dangerText).Grow(1).MinWidth(0).Ellipsis("…").SingleLine()
		if button(c, "retry", locales.CommonTryAgain(), "", false, pal) {
			e.load(e.url)
		}
		iconButton(c, "dismiss", closeIcon, locales.CommonClose(), pal, func() { e.err = "" })
	})
}

func (a *App) browserFind(c *ui.Context, pal *palette, e *webEntry) {
	f := &a.find
	if e.findText != f.query {
		a.findInPage(e, false, false)
	}
	bar := ui.Row(c.Key("find")).Absolute().Top(8).Right(12).Height(36).Padding(0, 4, 0, 12).Gap(4).
		AlignItems(ui.Center).Radius(rCard).Background(pal.popover).Label(locales.FindLabel())
	floating(bar, pal).Children(func() {
		ui.Icon(c, searchIcon).Size(14, 14).TextColor(pal.textMuted).Shrink(0)
		in := ui.TextInputBase(c.Key("q"), &f.query).Width(180).FontSize(fsBody).Placeholder(locales.FindPlaceholder()).Bind(&f.input)
		if f.focus {
			f.focus = false
			in.Focus().SetTextSelection(0, utf8.RuneCountInString(f.query))
		}
		if in.Submitted() {
			a.findInPage(e, true, c.Modifiers()&ui.Shift != 0)
		}
		count := ""
		switch {
		case f.query == "":
		case e.found.Matches == 0:
			count = locales.FindNoMatches()
		default:
			count = locales.FindCount(itoa(e.found.Active), itoa(e.found.Matches))
		}
		ui.Text(c, count).FontSize(fsSmall).FontFeatures("tnum").TextColor(pal.textFaint).SingleLine().MinWidth(56).TextAlign(ui.End).Margin(0, 4, 0, 0)
		iconButton(c, "previous", chevronUpIcon, a.tip(locales.ActionFindPrevious(), "find.previous"), pal, func() { a.findInPage(e, true, true) })
		iconButton(c, "next", chevronDownIcon, a.tip(locales.ActionFindNext(), "find.next"), pal, func() { a.findInPage(e, true, false) })
		iconButton(c, "close", closeIcon, locales.FindClose(), pal, func() { a.defer_(a.closeFind) })
	})
	if bar.Shortcut(0, ui.KeyEscape) {
		a.defer_(a.closeFind)
	}
}

func (a *App) findInPage(e *webEntry, next, back bool) {
	if e.view == nil {
		return
	}
	q := a.find.query
	e.findText = q
	e.findSeq++
	seq, page := e.findSeq, e.view.Page()
	if q == "" {
		e.found = mygo.FindResult{}
		go page.StopFindInPage()
		return
	}
	go func() {
		res, err := page.FindInPage(q, mygo.FindOptions{FindNext: next, Backward: back})
		a.update(func() {
			if err == nil && e.findSeq == seq {
				e.found = res
			}
		})
	}()
}
