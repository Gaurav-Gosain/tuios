package settings

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	tt "github.com/Gaurav-Gosain/tuios/internal/theme"
)

// Tuios is the theme setting that follows the theme of tuios.
const Tuios = "tuios"

// CardThemes are the themes the appearance page shows as cards, after the
// theme of tuios. More themes lists the others.
var CardThemes = []string{"tokyo_night", "catppuccin_latte", "gruvbox_dark"}

const (
	cardW = 112
	cardH = 70
)

var (
	cardRow   = s.Of(s.Direction(s.Horizontal), s.Gap(12), s.Wrap(true), s.Align(s.Start))
	cardBox   = s.Of(s.Gap(7), s.Width(cardW), s.Cursor(s.CursorPointer))
	cardLabel = s.Of(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…"))
	moreBtn   = s.Of(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 8, 0, 10), s.Gap(6), s.Radius(8), s.Align(s.Center),
		s.FontSize(12.5), s.TextColor(theme.Text2), s.Background(theme.Fill), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface)),
		s.AlignSelf(s.Start))
	dotRow  = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center))
	dotRing = s.Of(s.Width(32), s.Height(32), s.Radius(16), s.BorderWidth(2), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
	dotNote = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.Margin(0, 0, 0, 12))
)

type look struct {
	bg, fg, panel s.Color
	pal           [8]s.Color
}

func rgb(c roles.Color) s.Color { return s.RGB(c.R, c.G, c.B) }

var looks sync.Map

func lookOf(id string) look {
	if v, ok := looks.Load(id); ok {
		return v.(look)
	}
	var l look
	if t, ok := roles.FromTheme(id); ok {
		l.bg, l.fg = rgb(t.Background), rgb(t.Foreground)
		for i := range l.pal {
			l.pal[i] = rgb(t.Palette[i])
		}
	} else {
		_, d := theme.PalettesOf(theme.DefaultHue, theme.DefaultAccent)
		l.bg, l.fg = d.Base, d.Text
		l.pal = [8]s.Color{d.Base, d.Err, d.Ok, d.Need, d.Accent, d.Accent, d.Text2, d.Text}
	}
	l.panel = l.bg.Mix(l.fg, 0.07)
	looks.Store(id, l)
	return l
}

func (w *Window) tuiosTheme(dark bool) string {
	if w.d.TuiosTheme == nil {
		return ""
	}
	t := w.d.TuiosTheme()
	if !dark && t[1] != "" {
		return t[1]
	}
	return t[0]
}

var cardNames = map[string]string{"tokyo_night": "Tokyo Night", "catppuccin_latte": "Catppuccin Latte", "gruvbox_dark": "Gruvbox Dark", "nord": "Nord"}

func themeName(id string) string {
	if n, ok := cardNames[id]; ok {
		return n
	}
	n := tt.DisplayName(id)
	if strings.Contains(n, " ") {
		return n
	}
	var b strings.Builder
	prev := ' '
	for i, r := range strings.ReplaceAll(n, "_", " ") {
		switch {
		case i > 0 && unicode.IsUpper(r) && unicode.IsLower(prev):
			b.WriteRune(' ')
			b.WriteRune(r)
		case prev == ' ':
			b.WriteRune(unicode.ToUpper(r))
		default:
			b.WriteRune(r)
		}
		prev = r
	}
	return b.String()
}

func isDark(id string) bool {
	dark, _ := tt.ThemeIsDark(id)
	return dark
}

func (w *Window) setTheme(id string) {
	w.update(func(s *settings.Settings) {
		switch {
		case id == Tuios:
			s.LightTheme, s.DarkTheme = Tuios, Tuios
		case isDark(id):
			s.DarkTheme = id
		default:
			s.LightTheme = id
		}
	})
}

func (w *Window) themeCards() {
	ui.Row().Style(cardRow).Children(func() {
		w.card(Tuios, locales.SetThemeSameAsTuios())
		for _, id := range CardThemes {
			if _, ok := roles.FromTheme(id); ok {
				w.card(id, themeName(id))
			}
		}
	})
	ui.Row().Style(moreBtn).Focusable().Role(ui.RoleButton).Label("More themes").Menu(menu.Of(func(m *ui.Menu) {
		cur := w.d.Settings.Peek()
		for _, dark := range []bool{true, false} {
			name := "Dark themes"
			if !dark {
				name = "Light themes"
			}
			m.Submenu(name, func(m *ui.Menu) {
				for _, id := range tt.AvailableThemes() {
					if isDark(id) == dark {
						m.Item(themeName(id)).Checked(id == cur.DarkTheme || id == cur.LightTheme).OnClick(func() { w.setTheme(id) })
					}
				}
			})
		}
	})).Children(func() {
		ui.Text("More themes").Style(s.SingleLine(true))
		ui.Icon(iconChevron).Style(s.Width(12), s.Height(12), s.TextColor(theme.Text3))
	})
}

func (w *Window) card(id, name string) {
	on := func() bool {
		v := w.d.Settings.Get()
		if id == Tuios {
			return v.DarkTheme == Tuios && v.LightTheme == Tuios
		}
		return v.DarkTheme == id || v.LightTheme == id
	}
	shown := id
	if id == Tuios {
		shown = w.tuiosTheme(true)
	}
	l := lookOf(shown)
	el := ui.Column().Style(cardBox).Focusable().Role(ui.RoleRadio).Label(name).AccessSelected(on)
	el.OnClick(func() { w.setTheme(id) })
	el.OnShortcut(0, ui.KeyEnter, func() { w.setTheme(id) })
	el.Children(func() {
		ui.Box().Style(s.Width(cardW), s.Height(cardH), s.Radius(9), s.BorderWidth(2), s.Padding(2),
			s.BorderColor(func() s.Color {
				if on() {
					return theme.Accent()
				}
				return theme.Line2()
			})).Children(func() { preview(l) })
		ui.Text(name).Style(cardLabel, s.FontWeight(func() s.Weight {
			if on() {
				return s.Medium
			}
			return s.Regular
		}), s.TextColor(func() s.Color {
			if on() {
				return theme.Text()
			}
			return theme.Text2()
		}))
	})
}

func preview(l look) {
	line := func(c s.Color, wd float32) {
		ui.Box().Style(s.Height(2.5), s.Width(wd), s.Radius(1.25), s.Background(c))
	}
	dim := l.fg.Alpha(0.35)
	ui.Row().Style(s.Grow(1), s.Radius(6), s.Background(l.bg), s.Padding(6), s.Gap(5), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Style(s.Width(20), s.Gap(4)).Children(func() {
			line(l.pal[5], 14)
			line(dim, 12)
			line(dim, 10)
		})
		ui.Column().Style(s.Grow(1), s.Radius(3), s.Background(l.panel), s.Padding(5), s.Gap(4)).Children(func() {
			line(l.pal[2], 18)
			line(l.fg.Alpha(0.8), 28)
			line(l.pal[4], 20)
			line(l.fg.Alpha(0.6), 24)
		})
		ui.Column().Style(s.Width(28), s.Gap(5)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Radius(3), s.Background(l.panel), s.Padding(5), s.Gap(4)).Children(func() {
				line(l.pal[1], 14)
				line(l.fg.Alpha(0.6), 10)
			})
			ui.Box().Style(s.Grow(1), s.Radius(3), s.Background(l.panel))
		})
	})
}

var accentNames = map[string]string{"violet": "Violet", "blue": "Blue", "teal": "Teal", "green": "Green", "orange": "Orange", "pink": "Pink"}

func (w *Window) accentDots() {
	cur := bind(w, func(s *settings.Settings) *string { return &s.Accent })
	ui.Row().Style(dotRow).Children(func() {
		for _, name := range settings.Accents {
			light, dark := theme.AccentOf(theme.Accents[name])
			c := func() s.Color { return s.LightDark(light, dark) }
			on := func() bool { return cur.Get() == name }
			el := ui.Box().Style(dotRing, s.BorderColor(func() s.Color {
				if on() {
					return c()
				}
				return s.Transparent
			})).Focusable().Role(ui.RoleRadio).Label(accentNames[name]).AccessSelected(on).Tooltip(accentNames[name])
			el.OnClick(func() { cur.Set(name) })
			el.OnShortcut(0, ui.KeyEnter, func() { cur.Set(name) })
			el.Children(func() {
				ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(c), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Show(on, func() {
						ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(theme.AccentInk))
					})
				})
			})
		}
		ui.Text("Used for focus, selection and the main button.").Style(dotNote)
	})
}

// Service returns the status line of the tuios daemon.
func (w *Window) Service() string { return w.service.Get() }

func (w *Window) refreshService() {
	read := w.d.Service
	if read == nil {
		read = daemonStatus
	}
	post := w.post
	go func() {
		line := read()
		if post != nil {
			post(func() { w.service.Set(line) })
		}
	}()
}

func daemonStatus() string {
	c, err := client.Connect(true)
	if err != nil {
		return locales.SvcNotRunning()
	}
	defer c.Close()
	var st proto.State
	_ = c.Call("state", nil, &st)
	panes := 0
	for _, ss := range st.Sessions {
		panes += len(ss.Panes) + len(ss.Others) + len(ss.Minimized)
	}
	return locales.SvcRunning(strconv.Itoa(c.Welcome.PID), c.Welcome.App, len(st.Sessions), panes)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
