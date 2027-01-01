// Package reader is the reading panel of guios: one Markdown page over the
// panes, for an answer of the help and for the release notes. A page can come
// with others, which the left and right arrows step through.
package reader

import (
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/mdview"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Sizes of the panel, in DIPs.
const (
	Width  = 780
	Height = 640
	line   = 40
)

// Page is one text of the panel.
type Page struct {
	// Title heads the panel. Note is a mono line that says where the text
	// comes from.
	Title, Note string
	// Text is the page in Markdown.
	Text string
}

// Panel shows pages, one at a time. Make it once and put its View in the
// window's root.
type Panel struct {
	open  *ui.Signal[bool]
	at    *ui.Signal[int]
	pages []Page
	doc   *mdview.Doc
	place *ui.ScrollState
	// Ask, when set, asks an agent about page i. The key a and a button run it.
	Ask func(i int)
}

// New makes a closed panel.
func New() *Panel {
	return &Panel{open: ui.NewSignal(false), at: ui.NewSignal(0)}
}

// Show opens the panel on page at of pages. Call it from a handler. ask asks
// an agent about a page and may be nil.
func (p *Panel) Show(pages []Page, at int, ask func(i int)) {
	if at < 0 || at >= len(pages) {
		return
	}
	p.open.Set(false)
	p.pages, p.Ask = pages, ask
	p.at.Set(at)
	p.open.Set(true)
}

// Open tells whether the panel shows. It tracks.
func (p *Panel) Open() bool { return p.open.Get() }

// Close takes the panel off the screen.
func (p *Panel) Close() { p.open.Set(false) }

// Step goes to the next page, or back with a negative d. It stops at the ends.
func (p *Panel) Step(d int) {
	if n := p.at.Peek() + d; n >= 0 && n < len(p.pages) {
		p.at.Set(n)
	}
}

func (p *Panel) ask() {
	if p.Ask == nil {
		return
	}
	i := p.at.Peek()
	p.open.Set(false)
	p.Ask(i)
}

func (p *Panel) scroll(d float32) {
	y := p.place.Y()
	if _, to, ok := p.place.Target(); ok {
		y = to
	}
	p.place.ScrollTo(0, min(max(y+d, 0), p.place.MaxY()))
}

func (p *Panel) key(ev ui.KeyEvent) bool {
	if ev.Mods != 0 && ev.Mods != ui.Shift {
		return false
	}
	page := max(p.height()-4*line, line)
	switch ev.Key {
	case ui.KeyQ:
		p.Close()
	case ui.KeyLeft, ui.KeyH:
		p.Step(-1)
	case ui.KeyRight, ui.KeyL:
		p.Step(1)
	case ui.KeyUp, ui.KeyK:
		p.scroll(-line)
	case ui.KeyDown, ui.KeyJ:
		p.scroll(line)
	case ui.KeyPageUp:
		p.scroll(-page)
	case ui.KeyPageDown, ui.KeySpace:
		p.scroll(page)
	case ui.KeyHome:
		p.place.ScrollTo(0, 0)
	case ui.KeyEnd:
		p.place.ScrollTo(0, p.place.MaxY())
	case ui.KeyG:
		if ev.Mods == ui.Shift {
			p.place.ScrollTo(0, p.place.MaxY())
		} else {
			p.place.ScrollTo(0, 0)
		}
	case ui.KeyA:
		p.ask()
	default:
		return false
	}
	return true
}

func (p *Panel) height() float32 {
	return min(Height, max(ui.Current().Size().Peek().Height-120, 240))
}

var (
	scrim  = s.Of(s.Background(theme.Scrim))
	card   = s.Of(s.MaxWidth(s.Percent(94)), s.Radius(dialog.Radius), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), theme.SoftShadow(), s.Overflow(s.Clip), s.TextColor(theme.Text))
	head   = s.Of(s.Direction(s.Horizontal), s.Height(56), s.Padding(0, 16, 0, 28), s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line))
	name   = s.Of(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	note   = s.Of(s.Font(dialog.Mono), s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(3), s.MinWidth(0))
	foot   = s.Of(s.Direction(s.Horizontal), s.Height(48), s.Padding(0, 12, 0, 28), s.Gap(16), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line))
	hint   = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.NoShrink(true))
	hintBt = s.Of(s.Radius(6), s.Padding(4, 6), s.Margin(0, -6), s.Cursor(s.CursorPointer))
	keyCap = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.Padding(2, 6), s.Radius(5), s.Background(theme.Fill), s.TextColor(theme.Text2), s.SingleLine(true))
	word   = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.SingleLine(true))
)

// View makes the panel. Call it once in the window's view.
func (p *Panel) View() {
	win := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		p.doc = mdview.New(mdview.Options{Mono: dialog.Mono})
		p.place = ui.NewScrollState()
		backdrop.Style(scrim, theme.MotionScrimStyle())
		panel.Style(card, s.Width(Width), s.Height(func() float32 { return min(Height, max(win.Get().Height-120, 240)) }), theme.MotionSheetStyle()).
			Label(p.pages[p.at.Peek()].Title).Focusable().AutoFocus().OnKey(p.key)
		page := func() Page { return p.pages[p.at.Get()] }
		ui.Watch(p.at.Get, func(_, _ int) { p.place.ScrollTo(0, 0, ui.Animation{}) })
		ui.Row().Style(head).Children(func() {
			ui.Text(func() string { return page().Title }).Style(name)
			ui.Text(func() string { return page().Note }).Style(note)
			ui.Spacer()
			if len(p.pages) > 1 {
				ui.Text(func() string { return strconv.Itoa(p.at.Get()+1) + " of " + strconv.Itoa(len(p.pages)) }).
					Style(word, s.NoShrink(true))
			}
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.Scroll)).TrackScroll(p.place).Children(func() {
			p.doc.View(func() string { return page().Text })
		})
		ui.Row().Style(foot).Children(func() {
			keys("↑ ↓", "Scroll", nil)
			if len(p.pages) > 1 {
				keys("←", "Previous", func() { p.Step(-1) })
				keys("→", "Next", func() { p.Step(1) })
			}
			if p.Ask != nil {
				keys("a", "Ask an agent", p.ask)
			}
			ui.Spacer()
			dialog.SecondaryButton("Close", "Esc", p.Close)
		})
	})
}

func keys(k, what string, fn func()) {
	el := ui.Row().Style(hint)
	if fn != nil {
		el.Style(hint, hintBt, theme.ButtonHover()).Focusable().Role(ui.RoleButton).Label(what).KeepFocus().OnClick(fn)
	}
	el.Children(func() {
		ui.Text(k).Style(keyCap)
		ui.Text(what).Style(word)
	})
}
