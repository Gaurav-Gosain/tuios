// Package settings is the settings window of guios2: a nav of pages with a
// search field on the left, and the page on a pane card on the right. Each
// row binds a control to a field of the settings file, and a change is
// saved at once.
//
// Rows are data (page, group, row), so the search reads the labels and
// the details of every page without building their controls.
package settings

import (
	"embed"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

//go:embed icons/*.svg
var iconFiles embed.FS

func icon(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/lucide-" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

var (
	iconSearch  = icon("search")
	iconChevron = icon("chevron-down")
	iconCheck   = icon("check")
	iconClear   = icon("x")
)

// Sizes of the settings window, in DIPs.
const (
	NavWidth = 200
	Column   = 760
	RowH     = 48
)

// Deps is what the settings window needs.
type Deps struct {
	// Present shows the prepared settings in an embedded host instead of a native window.
	Present func(*Window)
	// Settings is the settings file as signals.
	Settings *ui.Signal[settings.Settings]
	// TuiosTheme is the theme of the tuios config, dark and light, for a
	// setting of "tuios". Nil for none.
	TuiosTheme func() [2]string
	// Notify shows a short message.
	Notify func(string)
	// RestartDaemon starts the tuios daemon again. Nil turns the row off.
	RestartDaemon func() error
	// Save writes the settings file. Nil for settings.Save.
	Save func(settings.Settings) error
	// Reveal shows a path in the file manager, Open opens it. Nil for the
	// system's.
	Reveal func(path string)
	Open   func(path string) error
	// Service reads the status line of the tuios daemon. Nil asks the
	// daemon.
	Service func() string
	// AtLogin and SetAtLogin read and set whether guios opens at login.
	// Nil for the system's.
	AtLogin    func() bool
	SetAtLogin func(bool) error
	// LoadConfig and SaveConfig read and write the tuios config. Nil for
	// the user's config.toml. Reload runs after a save.
	// Skills and Machines read the agent integrations and the linked
	// machines, Run runs the tuios command. Nil for the real ones.
	Skills     func() []Skill
	Machines   func() []Machine
	Run        func(args ...string) error
	LoadConfig func() (*config.UserConfig, error)
	SaveConfig func(*config.UserConfig) error
	Reload     func()
	// KeepAwakeSupported reports whether this system can inhibit sleep. When
	// nil or returning false, the keep-awake row is hidden.
	KeepAwakeSupported func() bool
	KeepAwakeMode      func() string
	SetKeepAwake       func(mode string)
	// OS selects the platform format for shortcut labels and window layout.
	// Empty uses runtime.GOOS.
	OS string
	// ShowTrafficLights draws macOS window buttons in headless Mac previews.
	ShowTrafficLights bool
}

// Window is the settings window.
type Window struct {
	d Deps
	// Page is the page shown, by id.
	Page *ui.Signal[string]
	// Query is the text of the search field.
	Query *ui.Signal[string]
	// SaveDelay is how long a change waits before the file is written, so
	// a slider writes once when it stops. Zero writes at once.
	SaveDelay time.Duration

	asker    *dialog.Asker
	win      *mygo.Window
	service  *ui.Signal[string]
	conf     *ui.Signal[*config.UserConfig]
	skills   *ui.Signal[[]Skill]
	lists    *ui.Signal[int]
	machines *ui.Signal[[]Machine]
	confErr  *ui.Signal[string]
	loading  *ui.Signal[bool]
	rec      *ui.Signal[target]
	kbScope  *ui.Signal[string]
	kb       *kbCache
	edit     *themeEdit
	post     func(func())

	mu      sync.Mutex
	pending *settings.Settings
	timer   *time.Timer
}

// New returns the settings window, not shown.
func New(d Deps) *Window {
	if d.Save == nil {
		d.Save = settings.Save
	}
	if d.Reveal == nil {
		d.Reveal = mygo.Shell.ShowItemInFolder
	}
	if d.Open == nil {
		d.Open = mygo.Shell.OpenPath
	}
	if d.LoadConfig == nil {
		d.LoadConfig = config.LoadUserConfig
	}
	if d.SaveConfig == nil {
		d.SaveConfig = func(c *config.UserConfig) error {
			_, err := config.SaveUserConfig(c)
			return err
		}
	}
	if d.AtLogin == nil {
		d.AtLogin = mygo.App.OpenAtLogin
	}
	if d.SetAtLogin == nil {
		d.SetAtLogin = mygo.App.SetOpenAtLogin
	}
	if d.Notify == nil {
		d.Notify = func(string) {}
	}
	w := &Window{d: d, Page: ui.NewSignal("general"), Query: ui.NewSignal(""), SaveDelay: 300 * time.Millisecond, asker: dialog.NewAsker(), service: ui.NewSignal(""),
		conf: ui.NewSignal[*config.UserConfig](nil), confErr: ui.NewSignal(""), loading: ui.NewSignal(false), rec: ui.NewSignal(target{}), kbScope: ui.NewSignal(""), kb: &kbCache{}, edit: newThemeEdit(),
		skills: ui.NewSignalFunc[[]Skill](nil, slices.Equal), lists: ui.NewSignal(0), machines: ui.NewSignalFunc[[]Machine](nil, slices.Equal)}
	w.loadConf()
	return w
}

// Open shows the window at page, "" for the page it showed last. Call it
// on the UI thread.
func (w *Window) Open(page string) {
	if page != "" && find(page) != nil {
		w.Page.Set(page)
	}
	w.loadConf()
	if w.d.Present != nil {
		w.d.Present(w)
		return
	}
	if w.win != nil {
		if w.win.IsMinimized() {
			w.win.Restore()
		}
		w.win.Show()
		w.win.Focus()
		return
	}
	opts := mygo.WindowOptions{
		Title: locales.SettingsTitle(), Width: 1000, Height: 680, MinWidth: 720, MinHeight: 480,
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 46,
		Content: ui.View(func() {
			theme.Apply()
			menu.Apply()
			w.View()
		}),
	}
	if runtime.GOOS == "darwin" {
		opts.StateKey = "settings"
	}
	w.win = mygo.NewWindow(opts)
	w.win.OnClosed(func() {
		w.flush()
		w.win = nil
		w.Query.Set("")
		w.release()
	})
}

func (w *Window) close() {
	if w.win != nil {
		w.win.Close()
	}
}

func (w *Window) update(fn func(*settings.Settings)) {
	next := w.d.Settings.Peek().Clone()
	fn(&next)
	w.d.Settings.Set(next)
	if w.SaveDelay <= 0 {
		w.save(next)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = &next
	if w.timer == nil {
		w.timer = time.AfterFunc(w.SaveDelay, w.flush)
	} else {
		w.timer.Reset(w.SaveDelay)
	}
}

func (w *Window) flush() {
	w.mu.Lock()
	p := w.pending
	w.pending = nil
	w.mu.Unlock()
	if p != nil {
		w.save(*p)
	}
}

func (w *Window) save(v settings.Settings) {
	if err := w.d.Save(v); err != nil {
		w.d.Notify(locales.ToastSaveSettingsFailed(err.Error()))
	}
}

var (
	frame     = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Align(s.Stretch), s.Background(theme.Base), s.TextColor(theme.Text))
	nav       = s.Of(s.Width(NavWidth), s.NoShrink(true), s.Gap(2), s.Padding(0, 10, 12, 10))
	navTitle  = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.Padding(0, 8), s.Height(46), s.Justify(s.Center))
	searchBox = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Gap(8), s.Padding(0, 8), s.Margin(4, 0, 10, 0), s.Radius(8), s.Align(s.Center),
		s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.Cursor(s.CursorText))
	searchIn = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3))
	navItem  = s.Of(s.Direction(s.Horizontal), s.Height(32), s.Padding(0, 10), s.Gap(10), s.Radius(8), s.Align(s.Center), s.FontSize(13.5),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Selection)))
	navIcon  = s.Of(s.Width(16), s.Height(16), s.NoShrink(true))
	navCount = s.Of(s.FontSize(11.5), s.TextColor(theme.Text3), s.FontFeatures("tnum"))
	none     = s.Of(s.FontSize(13), s.TextColor(theme.Text3), s.Padding(8, 10))
	card     = s.Of(s.Grow(1), s.MinWidth(0), s.Margin(6, 6, 6, 0), s.Radius(theme.PaneRadius), s.Background(theme.Pane),
		s.BorderWidth(1), s.BorderColor(theme.Line), s.Overflow(s.Clip))
	scroll    = s.Of(s.Grow(1), s.MinHeight(0))
	pageCol   = s.Of(s.MaxWidth(Column), s.Width(s.Fill), s.Padding(28, 32, 36, 32), s.Gap(22))
	pageTitle = s.Of(s.FontSize(20), s.FontWeight(s.Semibold), s.SingleLine(true))
	pageSub   = s.Of(s.FontSize(13), s.TextColor(theme.Text2), s.Margin(4, 0, 0, 0))
)

type shown struct {
	page, query string
	conf        *config.UserConfig
	lists       int
	scope       string
}

func (w *Window) targetOS() string {
	if w.d.OS != "" {
		return w.d.OS
	}
	return runtime.GOOS
}

func (w *Window) isMac() bool { return w.targetOS() == "darwin" }

// SetLoading toggles the loading state shown in the settings content pane.
func (w *Window) SetLoading(on bool) { w.loading.Set(on) }

// SetError sets a visible settings load error message, or "" to clear it.
func (w *Window) SetError(msg string) { w.confErr.Set(msg) }

func (w *Window) stepPage(delta int) {
	ids := w.navPages()
	if len(ids) == 0 {
		return
	}
	cur := w.shownPage()
	idx := slices.Index(ids, cur)
	if idx < 0 {
		idx = 0
	} else {
		idx = (idx + delta + len(ids)) % len(ids)
	}
	w.Page.Set(ids[idx])
}

// View is the content of the window. Call it in a window's view.
func (w *Window) View() {
	ctx := ui.Current()
	w.post = ctx.Post
	w.refreshService()
	w.refreshSkills()
	w.refreshMachines()
	esc := func() {
		switch {
		case w.rec.Peek() != target{}:
			w.rec.Set(target{})
		case w.Query.Peek() != "":
			w.Query.Set("")
		default:
			w.close()
		}
	}
	ui.Shortcut(0, ui.KeyEscape, esc)
	ui.Shortcut(ui.Cmd, ui.KeyW, w.close)
	ui.Shortcut(ui.Alt, ui.KeyDown, func() { w.stepPage(1) })
	ui.Shortcut(ui.Alt, ui.KeyUp, func() { w.stepPage(-1) })
	win := ui.Current().Size()
	navW := func() float32 {
		if sz := win.Get().Width; sz > 0 && sz < 820 {
			return 164
		}
		return NavWidth
	}
	colMaxW := func() float32 {
		if sz := win.Get().Width; sz >= 1800 {
			return 1040
		}
		return Column
	}
	ui.Row().Style(frame).Children(func() {
		top := float32(0)
		if w.isMac() && !w.d.ShowTrafficLights {
			top = 40
		}
		ui.Column().Style(nav, s.Width(navW), s.PaddingTop(top)).DragWindow().Children(func() {
			if w.d.ShowTrafficLights {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Padding(12, 8, 8, 8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(s.Hex("#ee615e")))
					ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(s.Hex("#edb23c")))
					ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(s.Hex("#31c154")))
				})
			}
			ui.Box().Style(navTitle).Children(func() { ui.Text(locales.SettingsTitle()) })
			w.search()
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.For(func() []string { return w.navPages() }, func(id string) string { return id }, func(id string) { w.navRow(find(id)) })
			})
			ui.Show(func() bool { return len(w.navPages()) == 0 }, func() { ui.Text(locales.CommonNoResults()).Style(none) })
		})
		bar := ui.Current().TitleBar()
		ui.Column().Style(card, s.MarginTop(func() float32 {
			if b := bar.Get(); b.Right > 0 {
				return max(b.Height, 46)
			}
			return 6
		})).Children(func() {
			ui.Show(w.loading.Get, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Spinner()
					ui.Text("Loading settings…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
			}, func() {
				ui.Show(func() bool { return w.confErr.Get() != "" }, func() {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(24)).Children(func() {
						ui.Text("Could not load settings").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Err))
						ui.Text(w.confErr).Style(s.FontSize(13), s.TextColor(theme.Text2))
					})
				}, func() {
					ui.ScrollView().Style(scroll).Children(func() {
						ui.DynamicOn(func() shown {
							return shown{w.shownPage(), w.Query.Get(), w.conf.Get(), w.lists.Get(), w.kbScope.Get()}
						}, func(k shown) {
							p := find(k.page)
							if p == nil {
								return
							}
							if k.query != "" && len(w.navPages()) == 0 {
								ui.Column().Style(s.Grow(1), s.Padding(48), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
									ui.Text(locales.CommonNoResults()).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(theme.Text2))
									ui.Text("Try another word or clear the search field.").Style(s.FontSize(13), s.TextColor(theme.Text3))
								})
								return
							}
							ui.Column().Style(pageCol, s.MaxWidth(colMaxW)).Children(func() {
								ui.Column().Children(func() {
									ui.Text(p.title()).Style(pageTitle)
									if p.sub != "" {
										ui.Text(p.sub).Style(pageSub)
									}
								})
								for _, g := range matching(p.groups(w), k.query) {
									w.group(g)
								}
							})
						})
					})
				})
			})
		})
	})
	w.asker.View()
	w.editorView()
	dialog.Toasts()
}

func (w *Window) search() {
	ui.Row().Style(searchBox, s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
		ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3), s.NoShrink(true))
		in := ui.TextInputBase(w.Query).Placeholder(locales.CommonSearch())
		in.Style(searchIn).Label(locales.SettingsSearchLabel()).FocusRing(false)
		ui.Show(func() bool { return w.Query.Get() != "" }, func() {
			ui.ButtonBase().Style(s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.Background(theme.Fill2), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer)).
				Label(locales.SettingsClearSearch()).OnClick(func() { w.Query.Set("") }).
				Children(func() { ui.Icon(iconClear).Style(s.Width(10), s.Height(10)) })
		})
	})
}

func (w *Window) navRow(p *page) {
	if p == nil {
		return
	}
	on := func() bool { return w.shownPage() == p.id }
	el := ui.Row().Style(navItem,
		s.Background(func() s.Color {
			if on() {
				return theme.Sel()
			}
			return s.Color{}
		}),
		s.TextColor(theme.Text), s.FontWeight(func() s.Weight {
			if on() {
				return s.Medium
			}
			return s.Regular
		})).Focusable().Role(ui.RoleTab).Label(p.title()).AccessSelected(on)
	el.OnClick(func() { w.Page.Set(p.id) })
	el.Children(func() {
		ui.Icon(p.icon).Style(navIcon, s.TextColor(func() s.Color {
			if on() {
				return theme.AccentText()
			}
			return theme.Text2()
		}))
		ui.Text(p.title()).Style(s.SingleLine(true), s.Grow(1))
		ui.Show(func() bool { return w.Query.Get() != "" }, func() {
			ui.Text(func() string { return strconv.Itoa(hits(p, w, w.Query.Get())) }).Style(navCount)
		})
	})
}

func (w *Window) navPages() []string {
	q := w.Query.Get()
	var ids []string
	for i := range pages {
		if q == "" || hits(&pages[i], w, q) > 0 {
			ids = append(ids, pages[i].id)
		}
	}
	return ids
}

func (w *Window) shownPage() string {
	id, q := w.Page.Get(), w.Query.Get()
	if q == "" {
		return id
	}
	if p := find(id); p != nil && hits(p, w, q) > 0 {
		return id
	}
	if ids := w.navPages(); len(ids) > 0 {
		return ids[0]
	}
	return id
}

func words(q string) []string { return strings.Fields(strings.ToLower(q)) }

func (r *row) matches(ws []string, group string) bool {
	hay := strings.ToLower(r.label + " " + r.detail + " " + r.words + " " + group)
	for _, w := range ws {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func matching(gs []group, q string) []group {
	ws := words(q)
	if len(ws) == 0 {
		return gs
	}
	var out []group
	for _, g := range gs {
		keep := g
		keep.rows = nil
		for _, r := range g.rows {
			if r.matches(ws, g.title) {
				keep.rows = append(keep.rows, r)
			}
		}
		head := g.head != nil && (&row{label: g.title, words: g.words}).matches(ws, "")
		if !head {
			keep.head = nil
		}
		if len(keep.rows) > 0 || keep.head != nil {
			out = append(out, keep)
		}
	}
	return out
}

func hits(p *page, w *Window, q string) int {
	n := 0
	for _, g := range matching(p.groups(w), q) {
		n += len(g.rows)
		if g.head != nil {
			n++
		}
	}
	return n
}
