// Package app is the tuios/ui gallery: every component, with a theme and
// depth switcher. The gallery command runs it in a terminal, and the live
// example serves it to a browser. Run and Tour take any reader and writer, so
// an SSH server can serve it too.
package app

import (
	"fmt"
	"image/color"
	"sync"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	uitea "tuios.dev/ui/tea"
	"tuios.dev/ui/token"
)

// ShotTime is the clock that still frames use, so they do not change from
// one run to the next.
var ShotTime = time.Date(2026, 12, 17, 12, 40, 0, 0, time.UTC)

// Depths are the colour depths the gallery cycles through.
var Depths = []token.Depth{token.TrueColor, token.Color256, token.Color16}

// PageNames returns the names of the pages, in order.
func PageNames() []string {
	out := make([]string, len(pages))
	for i, p := range pages {
		out[i] = p.Name
	}
	return out
}

// ThemeNames returns the names of the themes, in order.
func ThemeNames() []string {
	out := make([]string, len(themes))
	for i, t := range themes {
		out[i] = t.Name
	}
	return out
}

// Palette returns the ground, the ink and the 16 ANSI colours of the theme
// called name, as #rrggbb, so a web page can paint its terminal to match.
func Palette(name string) (ground, ink string, ansi []string) {
	s := themes[ThemeIndex(name)].Seeds
	for _, c := range s.ANSI {
		ansi = append(ansi, hex(c))
	}
	return hex(s.Ground), hex(s.Ink), ansi
}

func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// ThemeIndex returns the index of the theme called name, or 0.
func ThemeIndex(name string) int {
	for i, t := range themes {
		if t.Name == name {
			return i
		}
	}
	return 0
}

// Model is the gallery as a Bubble Tea model.
type Model struct {
	host         *uitea.Host
	page         int
	theme, depth int
	themeSet     bool
	demos        []Demo
	fitted       [][]*token.Fitted
	tabs         hit.ID
	footer       string
}

// New makes the gallery at w by h cells, on its first page.
func New(w, h int) *Model {
	m := &Model{demos: make([]Demo, len(pages)), tabs: hit.Key("gallery.tabs")}
	for i, p := range pages {
		m.demos[i] = p.New()
	}
	m.fitted = fitted()
	m.host = uitea.NewHost(w, h, m.fitted[0][0])
	return m
}

// Show selects a page, a theme and a depth by index.
func (m *Model) Show(page, theme, depth int) {
	m.page, m.theme, m.depth = page, theme, depth
	m.themeSet = true
	m.host.Frame.Theme = m.fitted[theme][depth]
}

// Frame is the frame the model draws into.
func (m *Model) Frame() *ui.Frame { return m.host.Frame }

var fitted = sync.OnceValue(fitAll)

func fitAll() [][]*token.Fitted {
	out := make([][]*token.Fitted, len(themes))
	for i, t := range themes {
		th := token.MustDerive(t.Seeds)
		for _, d := range Depths {
			out[i] = append(out[i], th.Fit(d))
		}
	}
	return out
}

// Init asks the terminal for its background, to pick the dark or the light
// theme.
func (m *Model) Init() bt.Cmd { return bt.RequestBackgroundColor }

func (m *Model) redraw() bt.Cmd {
	m.host.Frame.Theme = m.fitted[m.theme][m.depth]
	return m.host.Draw(time.Now(), m.Draw)
}

func (m *Model) Update(msg bt.Msg) (bt.Model, bt.Cmd) {
	switch msg := msg.(type) {
	case bt.WindowSizeMsg:
		m.host.Resize(msg.Width, msg.Height)
		return m, m.redraw()
	case bt.BackgroundColorMsg:
		if m.themeSet {
			return m, nil
		}
		m.theme = ThemeIndex("dark")
		if !msg.IsDark() {
			m.theme = ThemeIndex("light")
		}
		return m, m.redraw()
	case uitea.TickMsg:
		if !m.host.Tick(msg) {
			return m, nil
		}
		return m, m.redraw()
	}
	ev, ok := m.host.Event(msg)
	if !ok {
		return m, nil
	}
	switch {
	case ev.Is("ctrl+c"):
		return m, bt.Quit
	}
	if a := m.demos[m.page].Update(ev); !a.Used() {
		switch {
		case ev.Is("q"):
			return m, bt.Quit
		case ev.Is("ctrl+t"):
			m.theme = (m.theme + 1) % len(themes)
			m.themeSet = true
		case ev.Is("ctrl+d"):
			m.depth = (m.depth + 1) % len(Depths)
		case ev.Is("tab"):
			m.page = (m.page + 1) % len(pages)
		case ev.Is("shift+tab"):
			m.page = (m.page + len(pages) - 1) % len(pages)
		case ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press:
			if r, ok := m.host.Frame.Hits.At(ev.Mouse.X, ev.Mouse.Y); ok && r.ID == m.tabs.Sub(r.Index) {
				m.page = r.Index
			}
		}
	}
	return m, m.redraw()
}

func (m *Model) View() bt.View { return m.host.View() }

// Draw draws the current page and the chrome around it into f.
func (m *Model) Draw(f *ui.Frame) {
	drawChrome(f, m.page, themes[m.theme].Name, Depths[m.depth], m.tabs, m.footer)
	body := cell.Rect{X: 0, Y: 2, W: f.Buf.W, H: f.Buf.H - 4}
	m.demos[m.page].Draw(f, body)
}

func sumFrom(widths []int, first, last int) int {
	n := 0
	for i := first; i <= last; i++ {
		n += widths[i] + 1
	}
	return n
}

func drawChrome(f *ui.Frame, page int, theme string, depth token.Depth, tabs hit.ID, footer string) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	x := 2
	f.Set(x, 0, '◆', f.Style(ui.TextTone, 0))
	x += 2
	x += f.Text(x, 0, "tuios/ui", f.Style(ui.TextStrong, 0), 20) + 3
	widths := make([]int, len(pages))
	total := 0
	for i, p := range pages {
		widths[i] = len([]rune(p.Name)) + 2
		total += widths[i] + 1
	}
	label := len(theme) + 3 + len(depth.String()) + 2
	showLabel := x+total+label <= f.Buf.W
	first := 0
	for first < page && x+sumFrom(widths, first, page)+1 > f.Buf.W {
		first++
	}
	for i, p := range pages {
		if i < first {
			continue
		}
		if x+widths[i] > f.Buf.W {
			break
		}
		st := token.State(0)
		id := tabs.Sub(i)
		if f.Hovered(id) {
			st |= token.Hover
		}
		w := 0
		if i == page {
			w = kit.Badge(f, x, 0, p.Name, ui.Accent)
		} else {
			w = 1 + f.Text(x+1, 0, p.Name, f.Style(ui.TextMuted, st), 30) + 1
		}
		f.Region(hit.Region{Rect: cell.Rect{X: x, Y: 0, W: w, H: 1}, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		x += w + 1
	}
	if showLabel {
		right := f.Buf.W - 2
		right -= f.TextR(right, 0, depth.String(), f.Style(ui.TextFaint, 0))
		right -= 3
		f.TextR(right, 0, theme, f.Style(ui.TextMuted, 0))
	}
	if footer != "" {
		f.Text(2, f.Buf.H-1, footer, f.Style(ui.TextMuted, 0), f.Buf.W-4)
		return
	}
	kit.Hints(f, cell.Rect{X: 2, Y: f.Buf.H - 1, W: f.Buf.W - 4, H: 1}, []kit.Hint{
		{Key: "tab", Label: "next page", Priority: 3},
		{Key: "ctrl t", Label: "theme", Priority: 2},
		{Key: "ctrl d", Label: "depth", Priority: 2},
		{Key: "ctrl c", Label: "quit", Priority: 1},
	}, 2)
}
