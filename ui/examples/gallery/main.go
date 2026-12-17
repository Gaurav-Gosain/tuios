// Command gallery shows every tuios/ui component, with a theme and depth
// switcher. With -shot it draws every page at every theme and depth and
// writes PNG frames instead of running.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	uitea "tuios.dev/ui/tea"
	"tuios.dev/ui/token"
)

func main() {
	shotDir := flag.String("shot", "", "write every page at every theme and depth as PNG frames to this directory, then exit")
	only := flag.String("page", "", "with -shot, draw only the page with this name")
	cols := flag.Int("w", 132, "with -shot, the frame width in cells")
	rows := flag.Int("h", 40, "with -shot, the frame height in cells")
	font := flag.String("font", "/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-Regular.ttf", "with -shot, the font file")
	flag.Parse()
	if *shotDir != "" {
		if err := shots(*shotDir, *only, *cols, *rows, *font); err != nil {
			fmt.Fprintln(os.Stderr, "gallery:", err)
			os.Exit(1)
		}
		return
	}
	m := newModel(80, 24)
	if _, err := bt.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "gallery:", err)
		os.Exit(1)
	}
}

var depths = []token.Depth{token.TrueColor, token.Color256, token.Color16}

type model struct {
	host         *uitea.Host
	page         int
	theme, depth int
	demos        []Demo
	fitted       [][]*token.Fitted
	tabs         hit.ID
}

func newModel(w, h int) *model {
	m := &model{demos: make([]Demo, len(pages)), tabs: hit.Key("gallery.tabs")}
	for i, p := range pages {
		m.demos[i] = p.New()
	}
	m.fitted = fitAll()
	m.host = uitea.NewHost(w, h, m.fitted[0][0])
	return m
}

func fitAll() [][]*token.Fitted {
	out := make([][]*token.Fitted, len(themes))
	for i, t := range themes {
		th := token.MustDerive(t.Seeds)
		for _, d := range depths {
			out[i] = append(out[i], th.Fit(d))
		}
	}
	return out
}

func (m *model) Init() bt.Cmd { return nil }

func (m *model) redraw() bt.Cmd {
	m.host.Frame.Theme = m.fitted[m.theme][m.depth]
	return m.host.Draw(time.Now(), m.draw)
}

func (m *model) Update(msg bt.Msg) (bt.Model, bt.Cmd) {
	switch msg := msg.(type) {
	case bt.WindowSizeMsg:
		m.host.Resize(msg.Width, msg.Height)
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
	case ev.Is("ctrl+t"):
		m.theme = (m.theme + 1) % len(themes)
		return m, m.redraw()
	case ev.Is("ctrl+d"):
		m.depth = (m.depth + 1) % len(depths)
		return m, m.redraw()
	}
	if a := m.demos[m.page].Update(ev); !a.Used() {
		switch {
		case ev.Is("q"):
			return m, bt.Quit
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

func (m *model) View() bt.View { return m.host.View() }

func (m *model) draw(f *ui.Frame) {
	drawChrome(f, m.page, themes[m.theme].Name, depths[m.depth], m.tabs)
	body := cell.Rect{X: 0, Y: 2, W: f.Buf.W, H: f.Buf.H - 4}
	m.demos[m.page].Draw(f, body)
}

func drawChrome(f *ui.Frame, page int, theme string, depth token.Depth, tabs hit.ID) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	x := 2
	f.Set(x, 0, '◆', f.Style(ui.TextTone, 0))
	x += 2
	x += f.Text(x, 0, "tuios/ui", f.Style(ui.TextStrong, 0), 20) + 3
	for i, p := range pages {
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
	right := f.Buf.W - 2
	right -= f.TextR(right, 0, depth.String(), f.Style(ui.TextFaint, 0))
	right -= 3
	f.TextR(right, 0, theme, f.Style(ui.TextMuted, 0))
	kit.Hints(f, cell.Rect{X: 2, Y: f.Buf.H - 1, W: f.Buf.W - 4, H: 1}, []kit.Hint{
		{Key: "tab", Label: "next page", Priority: 3},
		{Key: "ctrl t", Label: "theme", Priority: 2},
		{Key: "ctrl d", Label: "depth", Priority: 2},
		{Key: "ctrl c", Label: "quit", Priority: 1},
	}, 2)
}
