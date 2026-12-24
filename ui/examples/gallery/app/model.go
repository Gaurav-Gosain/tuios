// Package app is the tuios/ui gallery: every component, with a theme and
// depth switcher. The gallery command runs it in a terminal, and the live
// example serves it to a browser. Run and Tour take any reader and writer, so
// an SSH server can serve it too.
package app

import (
	"fmt"
	"image/color"
	"strings"
	"sync"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
	uiagent "tuios.dev/ui/agent"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/motion"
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

// PageIndex returns the index of the page called name, or -1.
func PageIndex(name string) int {
	for i, p := range pages {
		if p.Name == name {
			return i
		}
	}
	return -1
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
	header       kit.Tabs
	footer       string
	slots        []cell.Rect
	chromeItems  [4]layout.Item
	picHints     []kit.Hint
	pal          kit.Palette
	palDo        []navAction
	palBuilt     bool
	motion       motion.Level
	input        time.Time
	last         time.Time
	frameDur     time.Duration
	clip         bt.Cmd
	support      bt.ImageSupportMsg
	cellsOnly    bool
	mx, my       int
	moused       bool
}

// New makes the gallery at w by h cells, on its first page.
func New(w, h int) *Model {
	m := &Model{demos: make([]Demo, len(pages)), header: kit.Tabs{ID: hit.Key("gallery.tabs"), Name: "pages", Items: make([]kit.Tab, len(pages))}, motion: motion.Full, input: time.Now()}
	for i, p := range pages {
		m.header.Items[i] = kit.Tab{Label: p.Name}
	}
	m.host = uitea.NewHost(w, h, Fitted(0, 0))
	return m
}

func (m *Model) demo(i int) Demo {
	if d := m.demos[i]; d != nil {
		return d
	}
	d := pages[i].New()
	if a, ok := d.(attacher); ok {
		a.attach(m)
	}
	m.demos[i] = d
	return d
}

// Open shows the page called name, when there is one.
func (m *Model) Open(name string) {
	for i, p := range pages {
		if p.Name == name {
			m.page = i
		}
	}
}

// Show selects a page, a theme and a depth by index.
func (m *Model) Show(page, theme, depth int) {
	m.page, m.theme, m.depth = page, theme, depth
	m.themeSet = true
	m.demo(page)
	m.host.Frame.Theme = Fitted(theme, depth)
}

// Fitted is the theme at index theme, fitted to depth index depth.
func Fitted(theme, depth int) *token.Fitted {
	fitMu.Lock()
	defer fitMu.Unlock()
	if fitCache == nil {
		fitCache = make([][]*token.Fitted, len(themes))
		derivedCache = make([]*token.Theme, len(themes))
	}
	if fitCache[theme] == nil {
		fitCache[theme] = make([]*token.Fitted, len(Depths))
	}
	if f := fitCache[theme][depth]; f != nil {
		return f
	}
	th := derivedCache[theme]
	if th == nil {
		th = token.MustDerive(themes[theme].Seeds)
		derivedCache[theme] = th
	}
	f := th.Fit(Depths[depth])
	fitCache[theme][depth] = f
	return f
}

// UI is the gallery as a kit app, for a host with no terminal such as
// uitest. Its Draw uses the theme of the frame it gets.
func (m *Model) UI() *UI { return &UI{m: m} }

// UI is the gallery as a kit app. Quit reports whether the person asked to
// quit.
type UI struct {
	m    *Model
	Quit bool
}

// Update handles one event.
func (u *UI) Update(ev ui.Event) ui.Action {
	if u.m.handle(ev) {
		u.Quit = true
	}
	return ui.Action{Kind: ui.Handled}
}

// Draw draws the gallery into f.
func (u *UI) Draw(f *ui.Frame) { u.m.Draw(f) }

// Agent lets agents read and drive the gallery. post delivers an event to
// the program, as Program.Send does.
func (m *Model) Agent(post func(ui.Event)) *uiagent.Link {
	m.host.Link = &uiagent.Link{Post: post}
	return m.host.Link
}

// Frame is the frame the model draws into.
func (m *Model) Frame() *ui.Frame { return m.host.Frame }

var footHints = []kit.Hint{
	{Key: "ctrl k", Label: "go to", Priority: 4},
	{Key: "tab", Label: "next page", Priority: 3},
	{Key: "ctrl t", Label: "theme", Priority: 2},
	{Key: "ctrl d", Label: "depth", Priority: 1},
	{Key: "ctrl c", Label: "quit", Priority: 2},
}

var (
	fitMu        sync.Mutex
	derivedCache []*token.Theme
	fitCache     [][]*token.Fitted
)

// Init asks the terminal for its background, to pick the dark or the light
// theme.
// It also asks how the terminal shows pictures. Until the terminal answers,
// or picturesWait is over, a picture shows its place only: to draw them all
// with block glyphs first takes longer than the answer.
func (m *Model) Init() bt.Cmd {
	m.host.Frame.Graphics = ui.GraphicsPixels
	return bt.Batch(bt.RequestBackgroundColor, bt.RequestImageSupport,
		bt.Tick(picturesWait, func(time.Time) bt.Msg { return picturesLate{} }))
}

const picturesWait = 300 * time.Millisecond

type picturesLate struct{}

func (m *Model) quit() bt.Cmd {
	if h, ok := any(m.host).(interface{ Quit() bt.Cmd }); ok {
		return h.Quit()
	}
	return bt.Quit
}

func (m *Model) pixels() bool {
	p := m.support.Protocol
	return p != bt.ImageProtocolAuto && p != bt.ImageProtocolHalfBlocks
}

func (m *Model) applyPictures() {
	msg := m.support
	if m.cellsOnly {
		msg.Protocol = bt.ImageProtocolHalfBlocks
	}
	m.host.ImageSupport(msg)
	if m.pixels() {
		label := "pictures: " + strings.ToLower(m.support.Protocol.String())
		if m.cellsOnly {
			label = "pictures: cells"
		}
		m.picHints = append(m.picHints[:0], footHints[:len(footHints)-1]...)
		m.picHints = append(m.picHints, kit.Hint{Key: "ctrl g", Label: label, Priority: 1}, footHints[len(footHints)-1])
	} else {
		m.picHints = nil
	}
}

func (m *Model) redraw() bt.Cmd {
	m.host.Frame.Theme = Fitted(m.theme, m.depth)
	return m.host.Draw(time.Now(), m.Draw)
}

const restAfter = 2 * time.Minute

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
	case picturesLate:
		if m.support.Protocol == bt.ImageProtocolAuto {
			m.host.Frame.Graphics = ui.GraphicsCells
			return m, m.redraw()
		}
		return m, nil
	case bt.ImageSupportMsg:
		m.support = msg
		m.applyPictures()
		return m, m.redraw()
	case uitea.TickMsg:
		if !m.host.Tick(msg) {
			return m, nil
		}
		if time.Since(m.input) > restAfter {
			return m, nil
		}
		return m, m.redraw()
	}
	prevHover := m.host.Frame.Hover
	prevCursor := hit.CursorDefault
	if m.moused {
		prevCursor = hitCursor(m.host.Frame.Hits, m.mx, m.my)
	}
	ev, ok := m.host.Event(msg)
	if !ok {
		return m, nil
	}
	m.input = time.Now()
	if ev.Kind == ui.MouseEvent {
		m.mx, m.my, m.moused = ev.Mouse.X, ev.Mouse.Y, true
	}
	quit, changed := m.handleEvent(ev)
	if quit {
		return m, m.quit()
	}
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion && !changed &&
		m.host.Frame.Hover == prevHover && hitCursor(m.host.Frame.Hits, ev.Mouse.X, ev.Mouse.Y) == prevCursor {
		return m, nil
	}
	if c := m.clip; c != nil {
		m.clip = nil
		return m, bt.Batch(m.redraw(), c)
	}
	return m, m.redraw()
}

func hitCursor(hm *hit.Map, x, y int) hit.Cursor {
	if hm == nil {
		return hit.CursorDefault
	}
	if r, ok := hm.At(x, y); ok {
		return r.Cursor
	}
	return hit.CursorDefault
}

func (m *Model) handle(ev ui.Event) (quit bool) {
	quit, _ = m.handleEvent(ev)
	return quit
}

func (m *Model) handleEvent(ev ui.Event) (quit, changed bool) {
	if ev.Is("ctrl+c") {
		return !m.clipboard(m.demo(m.page).Update(ev)), true
	}
	if m.navUpdate(ev) {
		if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion {
			return false, false
		}
		return false, true
	}
	if ev.Is("ctrl+k") {
		m.openPalette(m.last)
		return false, true
	}
	if ev.Kind == ui.MouseEvent {
		if a := m.header.Update(ev); a.Used() {
			m.page = m.header.Active
			return false, true
		}
	}
	if a := m.demo(m.page).Update(ev); a.Used() {
		m.clipboard(a)
		return false, true
	}
	switch {
	case ev.Is("q"):
		return true, true
	case ev.Is("ctrl+t"):
		m.theme = (m.theme + 1) % len(themes)
		m.themeSet = true
		return false, true
	case ev.Is("ctrl+d"):
		m.depth = (m.depth + 1) % len(Depths)
		return false, true
	case ev.Is("ctrl+g") && m.pixels():
		m.cellsOnly = !m.cellsOnly
		m.applyPictures()
		return false, true
	case ev.Is("tab"):
		m.page = (m.page + 1) % len(pages)
		return false, true
	case ev.Is("shift+tab"):
		m.page = (m.page + len(pages) - 1) % len(pages)
		return false, true
	}
	return false, false
}

func (m *Model) View() bt.View { return m.host.View() }

func (m *Model) clipboard(a ui.Action) bool {
	switch a.Kind {
	case ui.Copy, ui.Cut:
		m.clip = bt.SetClipboard(a.Text)
	case ui.Paste:
		m.clip = bt.ReadClipboard
	default:
		return false
	}
	return true
}

// Draw draws the current page and the chrome around it into f. The page
// gets the rows between the header and the hint row, and its cards may put
// their lips on the blank rows around them. Nothing it draws leaves them.
func (m *Model) Draw(f *ui.Frame) {
	start := time.Now()
	f.Theme = Fitted(m.theme, m.depth)
	f.Motion = m.motion
	m.last = f.Now
	m.drawChrome(f, themes[m.theme].Name, Depths[m.depth])
	if f.Buf.H < 6 {
		return
	}
	prev := f.Clip(cell.Rect{X: 0, Y: 1, W: f.Buf.W, H: f.Buf.H - 3})
	m.demo(m.page).Draw(f, cell.Rect{X: 0, Y: 2, W: f.Buf.W, H: f.Buf.H - 5})
	f.Restore(prev)
	m.drawPalette(f)
	m.frameDur = time.Since(start)
}

// FrameTime is how long the last draw took, chrome and page included.
func (m *Model) FrameTime() time.Duration { return m.frameDur }

func (m *Model) drawChrome(f *ui.Frame, theme string, depth token.Depth) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	ds := depth.String()
	lw := ui.Width(theme) + 3 + ui.Width(ds)
	m.chromeItems = [4]layout.Item{
		{Min: 1, Max: 1, Priority: 4},
		{Min: 8, Max: 8, Priority: 1},
		{Min: 16, Grow: 1, Priority: 3},
		{Min: lw, Max: lw, Priority: 2},
	}
	m.slots = layout.Row(cell.Rect{X: 2, Y: 0, W: f.Buf.W - 4, H: 1}, 2, m.chromeItems[:], m.slots)
	if s := m.slots[0]; !s.Empty() {
		f.Set(s.X, 0, '◆', f.Style(ui.TextTone, 0))
	}
	if s := m.slots[1]; !s.Empty() {
		f.Text(s.X, 0, "tuios/ui", f.Style(ui.TextStrong, 0), s.W)
	}
	m.header.Active = m.page
	m.header.Draw(f, m.slots[2])
	if s := m.slots[3]; !s.Empty() {
		x := s.X + s.W
		x -= f.TextR(x, 0, ds, f.Style(ui.TextFaint, 0))
		x -= f.TextR(x, 0, " · ", f.Style(ui.TextFaint, 0))
		f.TextR(x, 0, theme, f.Style(ui.TextMuted, 0))
	}
	foot := cell.Rect{X: 2, Y: f.Buf.H - 1, W: f.Buf.W - 4, H: 1}
	if m.footer != "" {
		f.TextCut(foot.X, foot.Y, m.footer, f.Style(ui.TextMuted, 0), foot.W)
		return
	}
	hs := footHints
	if len(m.picHints) > 0 {
		hs = m.picHints
	}
	textHints(f, foot, hs, 2)
}
