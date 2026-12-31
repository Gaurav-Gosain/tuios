package look

import (
	"path/filepath"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Panel shows one Look at a time in a card beside the panes, as quick look.
// Make it once and put its View in the window's root.
type Panel struct {
	// OnClose returns focus to the view that opened the panel.
	OnClose func()
	c       *ui.Context
	o       Options
	cur     *ui.Signal[*Look]
	full    *ui.Signal[bool]
}

// NewPanel makes a quick look panel.
func NewPanel(o Options) *Panel {
	return &Panel{o: o, cur: ui.NewSignal[*Look](nil), full: ui.NewSignal(false)}
}

// Open shows the file at path in the panel, in place of what it showed.
// Call it from a handler.
func (p *Panel) Open(path string) {
	p.OpenAt(path, 0)
}

// OpenAt shows the file with the requested text line in view.
func (p *Panel) OpenAt(path string, line int) {
	if l := p.cur.Peek(); l != nil {
		if l.Path == path && line == 0 {
			return
		}
		l.Close()
	}
	o := p.o
	o.Line = line
	p.cur.Set(openIn(p.c, path, o))
}

// Close hides the panel and lets its file go.
func (p *Panel) Close() {
	if l := p.cur.Peek(); l != nil {
		l.Close()
	}
	p.cur.Set(nil)
	p.full.Set(false)
	if p.OnClose != nil {
		p.OnClose()
	}
}

// ToggleFull lets the panel fill the stage, or puts it back beside the
// panes.
func (p *Panel) ToggleFull() { p.full.Update(func(f bool) bool { return !f }) }

const (
	panelMin   = 420
	panelShare = 0.45
)

var (
	card       = s.Of(s.Position(s.Absolute), s.Top(theme.TopBar), s.Bottom(theme.PaneGap), s.Right(theme.PaneGap), s.Radius(theme.PaneRadius), s.Overflow(s.Clip), s.BorderWidth(1), s.ZIndex(20))
	cardHeader = s.Of(s.Direction(s.Horizontal), s.Height(theme.PaneHeader), s.Padding(0, 8, 0, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	titleText  = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
	dirText    = s.Of(s.FontSize(12), s.SingleLine(true), s.Shrink(2), s.MinWidth(0), s.Ellipsis("…"))
	iconButton = s.Of(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer))
	hintRow    = s.Of(s.Direction(s.Horizontal), s.Height(32), s.NoShrink(true), s.Padding(0, 16), s.Gap(16), s.Align(s.Center))
	keyCap     = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.Padding(1, 5), s.Radius(4), s.SingleLine(true))
)

// View shows the panel while it has a file.
func (p *Panel) View() {
	p.c = ui.Current()
	win := p.c.Size()
	ui.Show(func() bool { return p.cur.Get() != nil }, func() {
		ui.DynamicOn(p.cur.Get, func(l *Look) {
			if l == nil {
				return
			}
			c := ui.Column().Style(card, s.Background(theme.Pane), s.BorderColor(theme.Line2),
				s.Width(func() s.Length {
					w := win.Get().Width
					if p.full.Get() {
						return s.Px(w - theme.SidebarWidth - 2*theme.PaneGap)
					}
					return s.Px(min(max(panelMin, w*panelShare), w-2*theme.PaneGap))
				}))
			c.Label("Quick look").Focusable().AutoFocus().OnKey(func(k ui.KeyEvent) bool { return p.key(l, k) })
			c.Children(func() {
				p.header(l)
				l.Bar()
				l.Body()
				hints()
			})
		})
	})
}

func (p *Panel) header(l *Look) {
	ui.Row().Style(cardHeader).Children(func() {
		ui.Text(l.Name).Style(titleText, s.TextColor(theme.Text)).Tooltip(l.Path)
		ui.Text(filepath.Dir(l.Path)).Style(dirText, s.TextColor(theme.Text3)).Tooltip(l.Path)
		ui.Box().Style(s.Grow(1))
		button(func() string {
			if p.full.Get() {
				return "Beside"
			}
			return "Fill"
		}, func() string {
			if p.full.Get() {
				return "Show beside the panes (f)"
			}
			return "Fill the window (f)"
		}, p.ToggleFull)
		button(func() string { return "Close" }, func() string { return "Close (Esc)" }, p.Close)
	})
}

func button(label, tip func() string, fn func()) {
	b := ui.Row().Style(iconButton, s.Hover(s.Background(s.Palette.Surface)))
	b.Label(label).Tooltip(tip).Focusable().Role(ui.RoleButton).KeepFocus().OnClick(fn)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.SingleLine(true))
	})
}

func glyph[V ui.StringValue](text V, tip func() string, fn func()) {
	b := ui.Row().Style(iconButton, s.MinWidth(28), s.Hover(s.Background(s.Palette.Surface)))
	b.Label(tip).Tooltip(tip).Focusable().Role(ui.RoleButton).KeepFocus().OnClick(fn)
	b.Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.SingleLine(true))
	})
}

func hints() {
	ui.Row().Style(hintRow).Children(func() {
		hint := func(keys, what string) {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(keys).Style(keyCap, s.TextColor(theme.Text2), s.Background(theme.Fill))
				ui.Text(what).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true))
			})
		}
		hint("Esc", "closes")
		hint("v", "shows the next view")
		hint("f", "fills the window")
	})
}

func (p *Panel) key(l *Look, k ui.KeyEvent) bool {
	plain := k.Mods == 0
	switch {
	case k.Key == ui.KeyEscape && plain:
		p.Close()
	case k.Key == ui.KeyV && plain:
		l.NextView(1)
	case k.Key == ui.KeyV && k.Mods == ui.Shift:
		l.NextView(-1)
	case k.Key == ui.KeyF && plain:
		p.ToggleFull()
	default:
		return l.Key(k)
	}
	return true
}

// Key runs the keys of the view that shows: zoom and play. It reports
// whether it took the key.
func (l *Look) Key(k ui.KeyEvent) bool {
	if !l.detected.Peek() || l.current(l.view.Peek()) != viewOwn {
		return false
	}
	if l.pd != nil {
		return l.pd.key(k)
	}
	if l.fm != nil {
		return l.fm.key(k)
	}
	if l.img == nil {
		return false
	}
	switch k.Key {
	case ui.KeyEqual:
		l.img.zoom(1.25)
	case ui.KeyMinus:
		l.img.zoom(0.8)
	case ui.Key0:
		l.img.zoom(0)
	case ui.KeySpace:
		l.img.togglePlay()
	default:
		return false
	}
	return true
}
