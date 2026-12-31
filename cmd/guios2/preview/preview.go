// Package preview implements the Dev Server Preview view of guios2: live
// discovery of listening dev servers via list-ports, a live embedded web view
// over a loopback tunnel (port-connect) with hover-outline element picking and
// click-to-comment delivery to the session's agent, and an explicit fallback
// elements list only where the platform has no embedded web view.
package preview

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/browser"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/webpreview"
)

// Server describes one listening web server discovered in a session.
type Server struct {
	Host    string
	Session string
	Window  string
	Port    int
	Addr    string
	Comm    string
	Title   string
}

// PageResult is the fetched HTML page used only when no web view is available.
type PageResult struct {
	StatusCode  int
	ContentType string
	Path        string
	Title       string
	Elements    []PageElement
	RawExcerpt  string
}

// Options wire Preview to daemon port discovery, a live web view + loopback
// gateway, fallback HTML fetching, and agent comment delivery.
type Options struct {
	MonoFont      string
	OnListServers func(ctx context.Context, host, session string) ([]Server, error)
	NewPage       func() (browser.Page, error)
	OpenGateway   func(ctx context.Context, host string, port int) (*webpreview.Gateway, error)
	OnFetchPage   func(ctx context.Context, host string, port int, pagePath string) (PageResult, error)
	OnSendComment func(host, session, message string) error
	OnBack        func()
	Notify        func(text string)
}

// Screen is the guios2 Dev Server Preview screen.
type Screen struct {
	Open            *ui.Signal[bool]
	Host            *ui.Signal[string]
	Session         *ui.Signal[string]
	Servers         *ui.Signal[[]Server]
	Selected        *ui.Signal[int]
	Path            *ui.Signal[string]
	PageTitle       *ui.Signal[string]
	PageURL         *ui.Signal[string]
	WebViewReady    *ui.Signal[bool]
	NoWebViewReason *ui.Signal[string]
	Picking         *ui.Signal[bool]
	Hovered         *ui.Signal[*PageElement]
	Picked          *ui.Signal[*PageElement]
	Elements        *ui.Signal[[]PageElement]
	RawExcerpt      *ui.Signal[string]
	CommentText     *ui.Signal[string]
	Loading         *ui.Signal[bool]
	PageLoading     *ui.Signal[bool]
	ErrText         *ui.Signal[string]
	StatusText      *ui.Signal[string]
	StatusErr       *ui.Signal[bool]

	opts Options
	ctx  *ui.Context
	seq  int

	mu          sync.Mutex
	page        browser.Page
	gw          *webpreview.Gateway
	gwHost      string
	gwPort      int
	pickInFly   bool
	lastHoverAt time.Time
}

// New creates a Dev Server Preview screen with empty initial state.
func New(opts Options) *Screen {
	if opts.MonoFont == "" {
		opts.MonoFont = "JetBrainsMono Nerd Font Mono"
	}
	return &Screen{
		Open:            ui.NewSignal(false),
		Host:            ui.NewSignal(""),
		Session:         ui.NewSignal(""),
		Servers:         ui.NewSignalFunc[[]Server](nil, func(a, b []Server) bool { return false }),
		Selected:        ui.NewSignal(0),
		Path:            ui.NewSignal("/"),
		PageTitle:       ui.NewSignal(""),
		PageURL:         ui.NewSignal(""),
		WebViewReady:    ui.NewSignal(false),
		NoWebViewReason: ui.NewSignal(""),
		Picking:         ui.NewSignal(false),
		Hovered:         ui.NewSignal[*PageElement](nil),
		Picked:          ui.NewSignal[*PageElement](nil),
		Elements:        ui.NewSignalFunc[[]PageElement](nil, func(a, b []PageElement) bool { return false }),
		RawExcerpt:      ui.NewSignal(""),
		CommentText:     ui.NewSignal(""),
		Loading:         ui.NewSignal(false),
		PageLoading:     ui.NewSignal(false),
		ErrText:         ui.NewSignal(""),
		StatusText:      ui.NewSignal(""),
		StatusErr:       ui.NewSignal(false),
		opts:            opts,
	}
}

// Close releases the active web view and loopback gateway.
func (sc *Screen) Close() {
	sc.mu.Lock()
	p := sc.page
	sc.page = nil
	gw := sc.gw
	sc.gw = nil
	sc.gwPort = 0
	sc.mu.Unlock()
	if p != nil {
		p.Destroy()
	}
	if gw != nil {
		gw.Close()
	}
	sc.WebViewReady.Set(false)
}

// Refresh queries listening dev servers for host and session and opens the
// first server automatically when none is selected.
func (sc *Screen) Refresh(host, sess string) {
	sc.Host.Set(host)
	sc.Session.Set(sess)
	if sc.opts.OnListServers == nil {
		sc.ErrText.Set("Preview is not connected. Start a dev server in this session and try again.")
		return
	}
	sc.Loading.Set(true)
	sc.ErrText.Set("")
	fn := sc.opts.OnListServers
	c := sc.ctx
	apply := func(list []Server, err error) {
		sc.Loading.Set(false)
		if err != nil {
			sc.ErrText.Set(err.Error())
			sc.Servers.Set(nil)
			return
		}
		sc.ErrText.Set("")
		sc.Servers.Set(list)
		if len(list) == 0 {
			sc.Selected.Set(0)
			sc.Elements.Set(nil)
			sc.PageTitle.Set("")
			sc.Hovered.Set(nil)
			sc.Picked.Set(nil)
			return
		}
		cur := sc.Selected.Peek()
		found := false
		for _, srv := range list {
			if srv.Port == cur {
				found = true
				break
			}
		}
		if !found {
			cur = list[0].Port
		}
		sc.OpenServer(cur, sc.Path.Peek())
	}
	if c == nil {
		list, err := fn(context.Background(), host, sess)
		apply(list, err)
		return
	}
	go func() {
		list, err := fn(context.Background(), host, sess)
		c.Post(func() { apply(list, err) })
	}()
}

// OpenServer opens pagePath from port in the live web view when the platform
// has one, or explains the missing web view and falls back to the element list.
func (sc *Screen) OpenServer(port int, pagePath string) {
	if port <= 0 {
		return
	}
	if pagePath == "" || !strings.HasPrefix(pagePath, "/") {
		pagePath = "/"
	}
	sc.Selected.Set(port)
	sc.Path.Set(pagePath)
	sc.Hovered.Set(nil)
	sc.Picked.Set(nil)
	sc.seq++
	seq := sc.seq
	host := sc.Host.Peek()
	sc.ErrText.Set("")

	if sc.tryOpenLiveWebView(host, port, pagePath) {
		return
	}
	sc.openFallbackList(seq, host, port, pagePath)
}

func (sc *Screen) ensurePage() (browser.Page, error) {
	sc.mu.Lock()
	p := sc.page
	sc.mu.Unlock()
	if p != nil {
		return p, nil
	}
	if sc.opts.NewPage == nil {
		return nil, fmt.Errorf("no embedded web view is available on this platform")
	}
	p, err := sc.opts.NewPage()
	if err != nil {
		return nil, err
	}
	if p == nil || p.View() == nil {
		return nil, fmt.Errorf("no embedded web view is available on this platform")
	}
	post := func(fn func()) {
		if sc.ctx != nil {
			sc.ctx.Post(fn)
			return
		}
		fn()
	}
	p.Listen(browser.Events{
		Title: func(title string) {
			post(func() {
				if title != "" {
					sc.PageTitle.Set(title)
					sc.updateServerTitle(sc.Selected.Peek(), title)
				}
			})
		},
		Loaded: func() {
			post(func() {
				sc.PageLoading.Set(false)
			})
		},
		Failed: func(_ int, why string) {
			post(func() {
				sc.PageLoading.Set(false)
				if why != "" {
					sc.ErrText.Set(why)
				}
			})
		},
		Navigated: func(u string) {
			post(func() {
				sc.PageURL.Set(u)
			})
		},
		Gone: func() {
			post(func() {
				sc.WebViewReady.Set(false)
			})
		},
	})
	sc.mu.Lock()
	sc.page = p
	sc.mu.Unlock()
	return p, nil
}

func (sc *Screen) ensureGateway(host string, port int) (*webpreview.Gateway, error) {
	sc.mu.Lock()
	if sc.gw != nil && sc.gwHost == host && sc.gwPort == port {
		gw := sc.gw
		sc.mu.Unlock()
		return gw, nil
	}
	old := sc.gw
	sc.gw = nil
	sc.mu.Unlock()
	if old != nil {
		old.Close()
	}
	if sc.opts.OpenGateway == nil {
		return nil, fmt.Errorf("preview gateway is not connected")
	}
	gw, err := sc.opts.OpenGateway(context.Background(), host, port)
	if err != nil {
		return nil, err
	}
	sc.mu.Lock()
	sc.gw = gw
	sc.gwHost = host
	sc.gwPort = port
	sc.mu.Unlock()
	return gw, nil
}

func (sc *Screen) tryOpenLiveWebView(host string, port int, pagePath string) bool {
	p, err := sc.ensurePage()
	if err != nil {
		sc.WebViewReady.Set(false)
		sc.NoWebViewReason.Set("No embedded web view is available on this platform. Showing the page elements list instead.")
		return false
	}
	gw, err := sc.ensureGateway(host, port)
	if err != nil {
		sc.ErrText.Set(err.Error())
		sc.WebViewReady.Set(true)
		sc.NoWebViewReason.Set("")
		return true
	}
	target := gw.Open(pagePath)
	sc.NoWebViewReason.Set("")
	sc.WebViewReady.Set(true)
	sc.PageURL.Set(target)
	sc.PageLoading.Set(true)
	if err := p.Load(target); err != nil {
		sc.PageLoading.Set(false)
		sc.ErrText.Set(err.Error())
	} else {
		sc.PageLoading.Set(false)
	}
	return true
}

func (sc *Screen) openFallbackList(seq int, host string, port int, pagePath string) {
	if sc.opts.OnFetchPage == nil {
		sc.ErrText.Set("Page fetch is not connected. Check that the dev server is running and try again.")
		return
	}
	sc.PageLoading.Set(true)
	fn := sc.opts.OnFetchPage
	c := sc.ctx
	apply := func(res PageResult, err error) {
		if sc.seq != seq {
			return
		}
		sc.PageLoading.Set(false)
		if err != nil {
			sc.ErrText.Set(err.Error())
			sc.Elements.Set(nil)
			sc.PageTitle.Set("")
			return
		}
		sc.ErrText.Set("")
		sc.PageTitle.Set(res.Title)
		sc.Elements.Set(res.Elements)
		sc.RawExcerpt.Set(res.RawExcerpt)
		if res.Title != "" {
			sc.updateServerTitle(port, res.Title)
		}
	}
	if c == nil {
		res, err := fn(context.Background(), host, port, pagePath)
		apply(res, err)
		return
	}
	go func() {
		res, err := fn(context.Background(), host, port, pagePath)
		c.Post(func() { apply(res, err) })
	}()
}

func (sc *Screen) updateServerTitle(port int, title string) {
	cur := sc.Servers.Peek()
	updated := false
	next := make([]Server, len(cur))
	copy(next, cur)
	for i := range next {
		if next[i].Port == port && next[i].Title != title {
			next[i].Title = title
			updated = true
		}
	}
	if updated {
		sc.Servers.Set(next)
	}
}

// StartPicking enables the hover-outline inspect overlay over the live web view.
func (sc *Screen) StartPicking() {
	sc.Picking.Set(true)
	sc.Hovered.Set(nil)
	sc.StatusText.Set("Hover to outline an element. Click to add a note. Press Esc to leave.")
	sc.StatusErr.Set(false)
}

// StopPicking leaves the inspect overlay and clears hover state.
func (sc *Screen) StopPicking() {
	sc.Picking.Set(false)
	sc.Hovered.Set(nil)
}

// LeaveInspect handles Esc: closes the note if open, or leaves pick mode.
func (sc *Screen) LeaveInspect() bool {
	if sc.Picked.Peek() != nil {
		sc.Picked.Set(nil)
		return true
	}
	if sc.Picking.Peek() {
		sc.StopPicking()
		return true
	}
	return false
}

// PickAt evaluates the inspect script at normalized coordinates (fx, fy in 0..1)
// on the active live web view. When commit is false it updates the hover
// outline; when commit is true it locks the element and opens the note beside it.
func (sc *Screen) PickAt(fx, fy float64, commit bool) {
	sc.mu.Lock()
	p := sc.page
	if p == nil {
		sc.mu.Unlock()
		return
	}
	if !commit {
		if sc.pickInFly || time.Since(sc.lastHoverAt) < 24*time.Millisecond {
			sc.mu.Unlock()
			return
		}
		sc.lastHoverAt = time.Now()
	}
	sc.pickInFly = true
	sc.mu.Unlock()

	code := PickCode(fx, fy)
	c := sc.ctx
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		raw, err := p.Eval(ctx, code)
		cancel()
		sc.mu.Lock()
		sc.pickInFly = false
		sc.mu.Unlock()
		if err != nil {
			return
		}
		el, ok := ParsePickResult(raw)
		apply := func() {
			if !ok {
				if !commit {
					sc.Hovered.Set(nil)
				}
				return
			}
			cp := el
			if commit {
				sc.Hovered.Set(&cp)
				sc.Picked.Set(&cp)
				sc.StatusText.Set("")
				return
			}
			if sc.Picking.Peek() {
				sc.Hovered.Set(&cp)
			}
		}
		if c != nil {
			c.Post(apply)
		} else {
			apply()
		}
	}
	if c == nil {
		run()
		return
	}
	go run()
}

// PickElement selects one element and opens the note card beside the preview.
func (sc *Screen) PickElement(el PageElement) {
	cp := el
	sc.Picked.Set(&cp)
	sc.StatusText.Set("")
}

// SendComment formats the selected element and comment safely and sends it to
// the session's agent. The draft is kept on error.
func (sc *Screen) SendComment() {
	picked := sc.Picked.Peek()
	if picked == nil {
		sc.StatusErr.Set(true)
		sc.StatusText.Set("Pick an element on the page first.")
		return
	}
	text := strings.TrimSpace(sc.CommentText.Peek())
	if text == "" {
		sc.StatusErr.Set(true)
		sc.StatusText.Set("Write a note before sending.")
		return
	}
	if sc.opts.OnSendComment == nil {
		sc.StatusErr.Set(true)
		sc.StatusText.Set("No agent is connected to receive notes.")
		return
	}
	port := sc.Selected.Peek()
	msg := FormatCommentMessage(text, port, *picked)
	host, sess := sc.Host.Peek(), sc.Session.Peek()
	fn := sc.opts.OnSendComment
	c := sc.ctx
	finish := func(err error) {
		if err != nil {
			sc.StatusErr.Set(true)
			sc.StatusText.Set(err.Error())
			if sc.opts.Notify != nil {
				sc.opts.Notify(err.Error())
			}
			return
		}
		sc.CommentText.Set("")
		sc.Picked.Set(nil)
		sc.Picking.Set(false)
		sc.Hovered.Set(nil)
		sc.StatusErr.Set(false)
		note := fmt.Sprintf("Sent page comment on %s.", picked.Selector)
		sc.StatusText.Set(note)
		if sc.opts.Notify != nil {
			sc.opts.Notify(note)
		}
	}
	if c == nil {
		finish(fn(host, sess, msg))
		return
	}
	go func() {
		err := fn(host, sess, msg)
		c.Post(func() { finish(err) })
	}()
}

var (
	pvIcChevLeft  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m15 18-6-6 6-6"/></svg>`))
	pvIcChevRight = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>`))
	pvIcGlobe     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18"/></svg>`))
	pvIcRefresh   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 0 0-9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M3 12a9 9 0 0 0 9 9 9.75 9.75 0 0 0 6.74-2.74L21 16"/><path d="M16 16h5v5"/></svg>`))
	pvIcTerm      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/></svg>`))
	pvIcComment   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>`))
	pvIcPick      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4 4l7.07 17 2.51-7.39L21 11.07z"/></svg>`))
)

var (
	pvTopBar    = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	pvCrumb     = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfacePressed)))
	pvWrap      = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 12, 12), s.Gap(12), s.MinHeight(0))
	pvLeftPane  = s.Of(s.Width(250), s.Height(s.Fill), s.NoShrink(true), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	pvRightPane = s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	pvHead      = s.Of(s.Direction(s.Horizontal), s.Height(52), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.NoShrink(true))
	pvBtn       = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true))
	pvSrvRow    = s.Of(s.Margin(3, 10), s.Padding(10, 12), s.Gap(3), s.Radius(9), s.BorderWidth(1), s.Cursor(s.CursorPointer))
	pvElCard    = s.Of(s.Padding(10, 14), s.Gap(4), s.Radius(9), s.BorderWidth(1), s.Cursor(s.CursorPointer), s.Width(s.Fill))
	pvFoot      = s.Of(s.Direction(s.Horizontal), s.Height(46), s.Padding(0, 16), s.Gap(10), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.NoShrink(true))
	pvSideNote  = s.Of(s.Width(320), s.Height(s.Fill), s.NoShrink(true), s.Padding(16), s.Gap(10), s.BorderWidth(0, 0, 0, 1))
)

// TopBar renders the Dev Server Preview breadcrumb bar.
func (sc *Screen) TopBar(st *store.Store) {
	sessName := func() string {
		if ss := st.Session(st.Selected.Get()); ss != nil {
			return ss.Name.Get()
		}
		return "Sessions"
	}
	back := func() {
		sc.Open.Set(false)
		if sc.opts.OnBack != nil {
			sc.opts.OnBack()
		}
	}
	bar := ui.Current().TitleBar()
	win := ui.Current().Size()
	compact := func() bool { return win.Get().Width < 960 }

	ui.Row().Style(pvTopBar, s.PaddingEnd(func() float32 { return bar.Get().Right + 16 })).DragWindow().Children(func() {
		ui.Row().Style(pvCrumb).Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Icon(pvIcChevLeft).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3))
			ui.Text(sessName).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		})
		ui.Icon(pvIcChevRight).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
		ui.Text("Preview").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return sc.Selected.Get() > 0 }, func() {
			ui.Text(func() string {
				return fmt.Sprintf("http://localhost:%d%s", sc.Selected.Get(), sc.Path.Get())
			}).Style(s.Font(sc.opts.MonoFont), s.FontSize(12), s.TextColor(theme.Text3), s.MarginEnd(8), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		})
		ui.Row().Style(pvCrumb, s.NoShrink(true), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line)).
			Focusable().Role(ui.RoleButton).Label("Refresh servers").OnClick(func() { sc.Refresh(sc.Host.Peek(), sc.Session.Peek()) }).Children(func() {
			ui.Icon(pvIcRefresh).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text2))
			ui.Text("Refresh").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true)).Hidden(compact)
		})
		ui.Row().Style(pvCrumb, s.NoShrink(true), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line)).
			Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Icon(pvIcTerm).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
			ui.Text("Show panes").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true)).Hidden(compact)
		})
	})
}

// View renders the Dev Server Preview screen.
func (sc *Screen) View() {
	sc.ctx = ui.Current()
	wrap := ui.Row().Style(pvWrap).Focusable().Label("Preview screen").OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods == 0 && ev.Key == ui.KeyEscape {
			if sc.LeaveInspect() {
				return true
			}
			sc.Open.Set(false)
			if sc.opts.OnBack != nil {
				sc.opts.OnBack()
			}
			return true
		}
		return false
	})
	wrap.Children(func() {
		sc.leftColumn()
		sc.rightColumn()
	})
}

func (sc *Screen) leftColumn() {
	win := ui.Current().Size()
	ui.Column().Style(pvLeftPane, s.Width(func() float32 {
		if win.Get().Width < 960 {
			return 176
		}
		return 250
	}), s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(pvHead, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
			ui.Icon(pvIcGlobe).Style(s.Width(15), s.Height(15), s.TextColor(theme.Text2))
			ui.Text("Dev servers").Style(s.FontSize(14.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				if sc.Loading.Get() {
					ui.Column().Style(s.Padding(20), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Spinner()
						ui.Text("Looking for servers…").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
					})
					return
				}
				srvs := sc.Servers.Get()
				if len(srvs) == 0 {
					ui.Column().Style(s.Padding(20), s.Gap(6)).Children(func() {
						ui.Text("No dev server found").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
						ui.Text("Start a web server in a pane. Click Refresh.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
					})
					return
				}
				for _, srv := range srvs {
					server := srv
					active := sc.Selected.Get() == server.Port
					bg := func() s.Color { return s.Transparent }
					if active {
						bg = theme.NavActive
					}
					name := server.Title
					if name == "" {
						name = server.Comm
					}
					if name == "" {
						name = "Web server"
					}
					ui.Column().Style(pvSrvRow, s.Background(bg), s.BorderColor(theme.Line)).
						Focusable().Role(ui.RoleButton).Label(fmt.Sprintf("Server port %d", server.Port)).
						OnClick(func() { sc.OpenServer(server.Port, "/") }).
						Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
								ui.Text(":"+strconv.Itoa(server.Port)).Style(s.Font(sc.opts.MonoFont), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
							})
							if server.Session != "" {
								ui.Text(server.Session).Style(s.FontSize(12), s.TextColor(theme.Text3))
							}
						})
				}
			})
		})
	})
}

func (sc *Screen) rightColumn() {
	noServer := func() bool { return sc.Selected.Get() == 0 }
	inactive := s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault))
	win := ui.Current().Size()
	compact := func() bool { return win.Get().Width < 960 }
	ui.Column().Style(pvRightPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(pvHead, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
			ui.Text(func() string {
				if t := sc.PageTitle.Get(); t != "" {
					return t
				}
				if p := sc.Selected.Get(); p > 0 {
					return fmt.Sprintf("Port %d", p)
				}
				return "Page preview"
			}).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.SingleLine(true), s.Ellipsis("…")).Hidden(compact)
			in := ui.TextInputBase(sc.Path).Placeholder("/").OnSubmit(func() {
				sc.OpenServer(sc.Selected.Peek(), sc.Path.Peek())
			})
			in.Style(s.Width(160), s.MinWidth(0), s.Shrink(1), s.Height(30), s.Padding(0, 10), s.Radius(7), s.BorderWidth(1),
				s.Background(theme.Well), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)), s.Font(sc.opts.MonoFont), s.FontSize(12),
				s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3), inactive).Label("Page path").FocusRing(false).Disabled(noServer)
			ui.ButtonBase().Style(pvBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text), inactive).
				Disabled(noServer).Label("Load path").OnClick(func() { sc.OpenServer(sc.Selected.Peek(), sc.Path.Peek()) }).
				Children(func() { ui.Text("Go") })
			ui.Show(func() bool { return !noServer() && sc.WebViewReady.Get() }, func() {
				ui.ButtonBase().Style(pvBtn,
					s.Background(func() s.Color {
						if sc.Picking.Get() {
							return theme.Accent()
						}
						return theme.Fill()
					}),
					s.BorderColor(theme.Line),
					s.TextColor(func() s.Color {
						if sc.Picking.Get() {
							return theme.AccentInk()
						}
						return theme.Text()
					})).
					Label("Pick element").OnClick(func() {
					if sc.Picking.Peek() {
						sc.StopPicking()
					} else {
						sc.StartPicking()
					}
				}).Children(func() {
					ui.Icon(pvIcPick).Style(s.Width(13), s.Height(13))
					ui.Text(func() string {
						if sc.Picking.Get() {
							return "Picking…"
						}
						return "Pick element"
					})
				})
			})
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					if noServer() {
						ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Padding(16), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(func() string {
								if len(sc.Servers.Get()) == 0 {
									return "No page to preview"
								}
								return "Select a dev server"
							}).Style(s.TextAlign(s.Center), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
						})
						return
					}
					if sc.WebViewReady.Get() {
						sc.liveWebViewStage()
						return
					}
					sc.fallbackListStage()
				})
			})
			sc.sideNotePanel()
		})
		ui.Row().Style(pvFoot, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
			ui.Show(func() bool { return sc.StatusText.Get() != "" }, func() {
				ui.Text(sc.StatusText.Get).Style(s.FontSize(12.5), s.TextColor(func() s.Color {
					if sc.StatusErr.Get() {
						return theme.Err()
					}
					return theme.Ok()
				}))
			})
			ui.Box().Style(s.Grow(1))
			ui.Text(func() string {
				if noServer() {
					return ""
				}
				if sc.Picking.Get() {
					return "Hover outlines an element. Click opens a note. Esc leaves."
				}
				return "Notes include the selector and visible text."
			}).Style(s.FontSize(12), s.MinWidth(0), s.MaxLines(2), s.Ellipsis("…"), s.TextColor(theme.Text3))
		})
	})
}

func (sc *Screen) liveWebViewStage() {
	sc.mu.Lock()
	p := sc.page
	sc.mu.Unlock()
	if p == nil || p.View() == nil {
		return
	}
	stage := ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Overflow(s.Clip))
	stage.Children(func() {
		ui.WebView(p.View()).Style(s.Width(s.Fill), s.Height(s.Fill))
		sc.outlineOverlay()
		ui.Show(sc.Picking.Get, func() {
			layer := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.BorderWidth(2), s.BorderColor(theme.Accent), s.Cursor(s.CursorCrosshair)).
				Focusable().Role(ui.RoleButton).Label("Pick page element overlay")
			layer.OnPointer(func(ev ui.PointerEvent) {
				b := layer.Bounds()
				if b.W <= 0 || b.H <= 0 {
					return
				}
				fx := float64(ev.X / b.W)
				fy := float64(ev.Y / b.H)
				switch ev.Kind {
				case ui.PointerMove:
					sc.PickAt(fx, fy, false)
				case ui.PointerRelease:
					sc.PickAt(fx, fy, true)
				}
			})
		})
	})
}

func (sc *Screen) outlineOverlay() {
	ui.Dynamic(func() {
		el := sc.Picked.Get()
		if el == nil {
			el = sc.Hovered.Get()
		}
		if el == nil {
			return
		}
		x0 := float32(min(max(el.Box[0], 0), 1)) * 100
		y0 := float32(min(max(el.Box[1], 0), 1)) * 100
		x1 := float32(min(max(el.Box[2], 0), 1)) * 100
		y1 := float32(min(max(el.Box[3], 0), 1)) * 100
		if x1 <= x0 || y1 <= y0 {
			return
		}
		ui.Box().Style(s.Position(s.Absolute),
			s.Left(s.Percent(x0)), s.Top(s.Percent(y0)),
			s.Width(s.Percent(x1-x0)), s.Height(s.Percent(y1-y0)),
			s.BorderWidth(2), s.BorderColor(theme.Accent),
			s.Background(func() s.Color { return theme.Accent().Alpha(0.12) }),
			s.Radius(4)).Children(func() {
			tagTop := float32(-24)
			if y0 < 8 {
				tagTop = 4
			}
			ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Top(tagTop), s.Height(20), s.Padding(0, 7), s.Gap(5),
				s.Radius(5), s.Background(theme.Accent), s.Align(s.Center)).Children(func() {
				ui.Text(el.Role).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(theme.AccentInk))
				if el.Selector != "" {
					ui.Text(el.Selector).Style(s.Font(sc.opts.MonoFont), s.FontSize(10.5), s.TextColor(theme.AccentInk))
				}
			})
		})
	})
}

func (sc *Screen) fallbackListStage() {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(16, 20), s.Gap(10), s.Width(s.Fill)).Children(func() {
			if reason := sc.NoWebViewReason.Get(); reason != "" {
				ui.Row().Style(s.Padding(10, 14), s.Gap(8), s.Radius(8), s.BorderWidth(1),
					s.Background(theme.Well), s.BorderColor(theme.Line2), s.Align(s.Center)).Children(func() {
					ui.Text(reason).Style(s.FontSize(12.5), s.TextColor(theme.Text2))
				})
			}
			if sc.PageLoading.Get() {
				ui.Column().Style(s.Padding(32), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Spinner()
					ui.Text("Loading page…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
				return
			}
			if errMsg := sc.ErrText.Get(); errMsg != "" {
				ui.Column().Style(s.Padding(16), s.Gap(6)).Children(func() {
					ui.Text("Could not load preview").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Err))
					ui.Text(errMsg).Style(s.FontSize(13), s.TextColor(theme.Text2))
				})
				return
			}
			els := sc.Elements.Get()
			if len(els) == 0 {
				ui.Column().Style(s.Padding(16), s.Gap(8)).Children(func() {
					ui.Text("Page loaded with no selectable HTML elements.").Style(s.FontSize(13), s.TextColor(theme.Text2))
					if raw := sc.RawExcerpt.Get(); raw != "" {
						ui.Text(raw).Style(s.Font(sc.opts.MonoFont), s.FontSize(12), s.TextColor(theme.Text3))
					}
				})
				return
			}
			picked := sc.Picked.Get()
			for _, el := range els {
				item := el
				isPicked := picked != nil && picked.ID == item.ID
				sc.elementView(item, isPicked)
			}
		})
	})
}

func (sc *Screen) elementView(el PageElement, picked bool) {
	bg, border := theme.Well, theme.Line
	if picked {
		bg, border = theme.AskCard, theme.Accent
	}
	ui.Column().Style(pvElCard, s.Background(bg), s.BorderColor(border), s.Hover(s.Background(s.Palette.SurfacePressed))).
		Focusable().Role(ui.RoleButton).Label(el.Words).
		OnClick(func() { sc.PickElement(el) }).
		Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Height(20), s.Padding(0, 7), s.Radius(5), s.Background(theme.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(el.Role).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
				})
				ui.Text(el.Selector).Style(s.Font(sc.opts.MonoFont), s.FontSize(11.5), s.TextColor(theme.Text3))
			})
			switch el.Role {
			case "heading":
				ui.Text(el.Words).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			case "button":
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Height(30), s.Padding(0, 12), s.Radius(7), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(el.Words).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text))
					})
				})
			case "link":
				ui.Text(el.Words).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
			default:
				ui.Text(el.Words).Style(s.FontSize(13.5), s.LineHeight(1.45), s.TextColor(theme.Text))
			}
		})
}

func (sc *Screen) sideNotePanel() {
	ui.Show(func() bool { return sc.Picked.Get() != nil }, func() {
		el := sc.Picked.Get()
		if el == nil {
			return
		}
		ui.Column().Style(pvSideNote, s.Background(theme.AskCard), s.BorderColor(theme.Line)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Icon(pvIcComment).Style(s.Width(14), s.Height(14), s.TextColor(theme.AccentText))
				ui.Text("Note on "+el.Role).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
				ui.ButtonBase().Style(pvBtn, s.Height(26), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text3)).
					Label("Cancel comment").OnClick(func() { sc.Picked.Set(nil) }).
					Children(func() { ui.Text("Esc") })
			})
			ui.Text(el.Selector).Style(s.Font(sc.opts.MonoFont), s.FontSize(12), s.TextColor(theme.AccentText), s.SingleLine(true), s.Ellipsis("…"))
			if el.Words != "" {
				ui.Column().Style(s.Padding(8, 10), s.Radius(7), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
					ui.Text(el.Words).Style(s.FontSize(12.5), s.TextColor(theme.Text2), s.MaxLines(3), s.Ellipsis("…"))
				})
			}
			in := ui.TextInputBase(sc.CommentText).Placeholder("Tell the agent what to change…").OnSubmit(sc.SendComment)
			in.Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Radius(8), s.BorderWidth(1),
				s.Background(theme.Well), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)), s.FontSize(13), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).
				Label("Page comment text").AutoFocus().FocusRing(false)
			ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
				ui.ButtonBase().Style(pvBtn, s.Height(32), s.Background(theme.Accent), s.BorderColor(s.Transparent), s.TextColor(theme.AccentInk)).
					Label("Send comment").OnClick(sc.SendComment).
					Children(func() { ui.Text("Send comment") })
			})
		})
	})
}
